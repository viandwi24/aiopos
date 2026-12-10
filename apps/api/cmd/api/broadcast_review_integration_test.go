//go:build integration

package main

// Fixes of the wave 8 review for MOD-10 (docs/qa/review-wave8.md: M2, M3, M4, m1 to m3). Real Postgres.

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/modules/broadcast/api"
	"pos/api/internal/modules/broadcast/provider"
)

func tokenOf(c api.Consent) string { return strings.TrimPrefix(c.OptInLink, "https://web.test/promo/") }

// M2: a consent belongs to the phone it was given for.
func TestBroadcastConsentIsBoundToThePhone(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	ani := w.customer(t, biz, "Ani", "081234567890")
	w.optIn(t, biz, ani)
	elig := func() int64 {
		p, err := w.svc.PreviewSegment(ctx, biz, api.Segment{})
		if err != nil {
			t.Fatal(err)
		}
		return p.Eligible
	}
	if elig() != 1 {
		t.Fatal("opted in customer is not eligible")
	}
	// The same number written another way is still the same number.
	w.exec(t, biz, `update customers set phone = '+62 812-3456-7890' where id = $1`, ani)
	if elig() != 1 {
		t.Fatal("a reformatted phone cancelled the consent")
	}

	// A recipient is made, then the phone is changed (a fix of a typo, or a number taken over by someone else).
	mock := w.campaign(t, biz, api.ModeMock, api.Segment{}, nil)
	manual := w.campaign(t, biz, api.ModeManual, api.Segment{}, nil)
	for _, c := range []api.Campaign{mock, manual} {
		if _, err := w.svc.Send(ctx, biz, c.ID, w.by); err != nil {
			t.Fatal(err)
		}
	}
	rec := w.recipients(t, biz, manual.ID)[ani]
	if l, err := w.svc.RecipientLink(ctx, biz, manual.ID, rec.ID); err != nil || l.WaLink == nil {
		t.Fatalf("link before the phone changed: %+v %v", l, err)
	}
	w.exec(t, biz, `update customers set phone = '089999999999' where id = $1`, ani)

	if elig() != 0 {
		t.Fatal("a customer whose phone changed is still eligible")
	}
	if c, _ := w.svc.Consent(ctx, biz, ani); c.Status != api.StatusNone {
		t.Fatalf("status after the phone changed = %s, want none (needs a new consent)", c.Status)
	}
	if s, _ := w.svc.Summary(ctx, biz); s.OptedIn != 0 {
		t.Fatalf("summary counts %d opted in", s.OptedIn)
	}
	// Segment: nobody. Worker: skips with no_consent and sends nothing. wa.me: no link when listed or tapped.
	if _, err := w.svc.Send(ctx, biz, w.campaign(t, biz, api.ModeMock, api.Segment{}, nil).ID, w.by); code(err) != "broadcast_no_recipients" {
		t.Fatalf("a campaign reached a customer with a new phone: %v", err)
	}
	if n, err := w.svc.RunWorker(ctx); err != nil || n != 0 {
		t.Fatalf("worker sent %d (%v) to a changed phone", n, err)
	}
	if r := w.recipients(t, biz, mock.ID)[ani]; r.Status != api.RecipientSkipped || r.SkipReason == nil || *r.SkipReason != api.SkipNoConsent {
		t.Fatalf("mock recipient: %+v", r)
	}
	if r := w.recipients(t, biz, manual.ID)[ani]; r.WaLink != nil {
		t.Fatal("the list still offers a wa.me link for a changed phone")
	}
	if l, _ := w.svc.RecipientLink(ctx, biz, manual.ID, rec.ID); l.WaLink != nil {
		t.Fatal("a wa.me link was made for a changed phone")
	}

	// Agreeing again for the new number brings the customer back.
	w.optIn(t, biz, ani)
	if elig() != 1 {
		t.Fatal("a new consent for the new phone did not count")
	}
	if n := w.count(t, biz, `select count(*) from broadcast_consent_events where customer_id = $1 and kind = 'opt_in'`, ani); n != 2 {
		t.Fatalf("opt_in events = %d, want 2", n)
	}
}

// M3: an archived customer is never messaged, and can always stop.
func TestBroadcastArchivedCustomers(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	gone := w.customer(t, biz, "Diarsipkan", "081111111111")
	stops := w.customer(t, biz, "Balas STOP", "082222222222")
	links := w.customer(t, biz, "Tautan Lama", "083333333333")
	stay := w.customer(t, biz, "Tetap", "084444444444")
	for _, c := range []uuid.UUID{gone, stops, links, stay} {
		w.optIn(t, biz, c)
	}
	tokens := map[uuid.UUID]string{}
	for _, c := range []uuid.UUID{links} {
		v, _ := w.svc.Consent(ctx, biz, c)
		tokens[c] = tokenOf(v)
	}

	camp := w.campaign(t, biz, api.ModeMock, api.Segment{}, nil)
	if _, err := w.svc.Send(ctx, biz, camp.ID, w.by); err != nil {
		t.Fatal(err)
	}
	// All three are archived while their message is still pending.
	w.exec(t, biz, `update customers set archived_at = now() where id = any($1)`, []uuid.UUID{gone, stops, links})
	if n, err := w.svc.RunWorker(ctx); err != nil || n != 1 {
		t.Fatalf("worker sent %d (%v), want 1 (only the customer still active)", n, err)
	}
	recs := w.recipients(t, biz, camp.ID)
	for _, c := range []uuid.UUID{gone, stops, links} {
		if r := recs[c]; r.Status != api.RecipientSkipped || r.SkipReason == nil || *r.SkipReason != api.SkipArchived {
			t.Fatalf("archived recipient: %+v", r)
		}
	}
	if recs[stay].Status != api.RecipientSent {
		t.Fatalf("the active customer: %+v", recs[stay])
	}
	if got, _ := w.svc.Campaign(ctx, biz, camp.ID); got.Status != api.CampaignDone {
		t.Fatalf("campaign %s, want done", got.Status)
	}

	// The unsubscribe link of an archived customer still works; agreeing does not.
	pc, err := w.svc.PublicConsentChange(ctx, tokens[links], api.ActionOptOut)
	if err != nil || pc.Status != api.StatusOptedOut {
		t.Fatalf("opt out by link of an archived customer: %+v %v", pc, err)
	}
	if _, err := w.svc.PublicConsentChange(ctx, tokens[links], api.ActionOptIn); code(err) != "broadcast_link_invalid" {
		t.Fatalf("opt in of an archived customer: %v", err)
	}
	if _, err := w.svc.RecordConsent(ctx, biz, gone, api.ActionOptIn, w.by); code(err) != "broadcast_not_found" {
		t.Fatalf("staff opt in of an archived customer: %v", err)
	}
	if c, err := w.svc.RecordConsent(ctx, biz, gone, api.ActionOptOut, w.by); err != nil || c.Status != api.StatusOptedOut {
		t.Fatalf("staff opt out of an archived customer: %+v %v", c, err)
	}

	// STOP as a reply from an archived customer is honoured (it used to be a 404 the provider would drop).
	other := w.campaign(t, biz, api.ModeMock, api.Segment{}, nil)
	w.exec(t, biz, `update customers set archived_at = null where id = $1`, stops)
	if _, err := w.svc.Send(ctx, biz, other.ID, w.by); err != nil {
		t.Fatal(err)
	}
	if n, err := w.svc.RunWorker(ctx); err != nil || n < 1 {
		t.Fatalf("worker: %d %v", n, err)
	}
	ref := w.providerRef(t, biz, w.recipients(t, biz, other.ID)[stops].ID)
	w.exec(t, biz, `update customers set archived_at = now() where id = $1`, stops)
	if err := w.event(t, ref, provider.EventStop, true); err != nil {
		t.Fatalf("STOP of an archived customer: %v", err)
	}
	if c, _ := w.svc.Consent(ctx, biz, stops); c.Status != api.StatusOptedOut || c.Source == nil || *c.Source != api.SourceStopReply {
		t.Fatalf("after STOP: %+v", c)
	}
}

// M4: the link key is the module's own; a retired key still stops, never agrees.
func TestBroadcastLinkKeyRotation(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	ani := w.customer(t, biz, "Ani", "081234567890")
	budi := w.customer(t, biz, "Budi", "081234567891")
	w.optIn(t, biz, ani)
	oldAni, _ := w.svc.Consent(ctx, biz, ani)
	oldBudi, _ := w.svc.Consent(ctx, biz, budi)
	if !strings.Contains(oldAni.OptInLink, "/promo/k1.") {
		t.Fatalf("the link does not name its key: %s", oldAni.OptInLink)
	}

	rotated := w.serviceWith(t, linkRing(t, "k2", testLinkSecret2, map[string][]byte{"k1": []byte(testLinkSecret1)}))
	newBudi, _ := rotated.Consent(ctx, biz, budi)
	if !strings.Contains(newBudi.OptInLink, "/promo/k2.") {
		t.Fatalf("new links are not signed by the new key: %s", newBudi.OptInLink)
	}
	// The unsubscribe link sent before the rotation still stops the messages.
	if pc, err := rotated.PublicConsentChange(ctx, tokenOf(oldAni), api.ActionOptOut); err != nil || pc.Status != api.StatusOptedOut {
		t.Fatalf("a link of a retired key could not stop: %+v %v", pc, err)
	}
	// ... but it cannot create consent, and neither can a forged one.
	if _, err := rotated.PublicConsentChange(ctx, tokenOf(oldBudi), api.ActionOptIn); code(err) != "broadcast_link_invalid" {
		t.Fatalf("a retired key agreed: %v", err)
	}
	if pc, err := rotated.PublicConsentChange(ctx, tokenOf(newBudi), api.ActionOptIn); err != nil || pc.Status != api.StatusOptedIn {
		t.Fatalf("the current key could not agree: %+v %v", pc, err)
	}
	// Dropping the old key from the ring revokes its links.
	dropped := w.serviceWith(t, linkRing(t, "k2", testLinkSecret2, nil))
	if _, err := dropped.PublicConsent(ctx, tokenOf(oldBudi)); code(err) != "broadcast_link_invalid" {
		t.Fatalf("a dropped key still works: %v", err)
	}
}

// m2: staff cannot undo a stop the customer made; only the customer can.
func TestBroadcastStaffCannotUndoCustomerStop(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	ani := w.customer(t, biz, "Ani", "081234567890")
	budi := w.customer(t, biz, "Budi", "081234567891")
	cika := w.customer(t, biz, "Cika", "081234567892")
	for _, c := range []uuid.UUID{ani, budi, cika} {
		w.optIn(t, biz, c)
	}
	v, _ := w.svc.Consent(ctx, biz, ani)
	if _, err := w.svc.PublicConsentChange(ctx, tokenOf(v), api.ActionOptOut); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.RecordConsent(ctx, biz, ani, api.ActionOptIn, w.by); code(err) != "broadcast_customer_opted_out" {
		t.Fatalf("staff undid the customer's own unsubscribe: %v", err)
	}
	if c, _ := w.svc.Consent(ctx, biz, ani); c.Status != api.StatusOptedOut {
		t.Fatalf("status %s", c.Status)
	}
	// The customer can come back through their own link, and that is recorded as theirs.
	if pc, err := w.svc.PublicConsentChange(ctx, tokenOf(v), api.ActionOptIn); err != nil || pc.Status != api.StatusOptedIn {
		t.Fatalf("customer re-consent: %+v %v", pc, err)
	}
	if c, _ := w.svc.Consent(ctx, biz, ani); c.Source == nil || *c.Source != api.SourceLink {
		t.Fatalf("source %v", c.Source)
	}

	// A stop recorded by staff can be undone by staff (the customer asked in person).
	if _, err := w.svc.RecordConsent(ctx, biz, budi, api.ActionOptOut, w.by); err != nil {
		t.Fatal(err)
	}
	if c, err := w.svc.RecordConsent(ctx, biz, budi, api.ActionOptIn, w.by); err != nil || c.Status != api.StatusOptedIn {
		t.Fatalf("staff re-consent after a staff stop: %+v %v", c, err)
	}
	// A STOP reply that follows a staff-recorded stop takes it over: from then on only the customer can undo it.
	if _, err := w.svc.RecordConsent(ctx, biz, cika, api.ActionOptOut, w.by); err != nil {
		t.Fatal(err)
	}
	cv, _ := w.svc.Consent(ctx, biz, cika)
	if _, err := w.svc.PublicConsentChange(ctx, tokenOf(cv), api.ActionOptOut); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.RecordConsent(ctx, biz, cika, api.ActionOptIn, w.by); code(err) != "broadcast_customer_opted_out" {
		t.Fatalf("staff undid a stop the customer repeated: %v", err)
	}
}

// m3: the manual link is checked again when tapped, and pending rows nobody may message never hold a campaign open.
func TestBroadcastManualLinkRecheckAndFinish(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	ani := w.customer(t, biz, "Ani", "081234567890")
	budi := w.customer(t, biz, "Budi", "081234567891")
	late := w.customer(t, biz, "Lambat", "081234567892")
	for _, c := range []uuid.UUID{ani, budi} {
		w.optIn(t, biz, c)
	}
	camp := w.campaign(t, biz, api.ModeManual, api.Segment{}, nil)
	if _, err := w.svc.Send(ctx, biz, camp.ID, w.by); err != nil {
		t.Fatal(err)
	}
	recs := w.recipients(t, biz, camp.ID)
	// The owner's list was read while Budi was opted in; he stops; the owner taps the old link.
	if recs[budi].WaLink == nil {
		t.Fatal("no link for an opted-in recipient")
	}
	if _, err := w.svc.RecordConsent(ctx, biz, budi, api.ActionOptOut, w.by); err != nil {
		t.Fatal(err)
	}
	if l, err := w.svc.RecipientLink(ctx, biz, camp.ID, recs[budi].ID); err != nil || l.WaLink != nil || l.Status != api.RecipientSkipped {
		t.Fatalf("the tap after a stop got a link: %+v %v", l, err)
	}
	if l, err := w.svc.RecipientLink(ctx, biz, camp.ID, recs[ani].ID); err != nil || l.WaLink == nil {
		t.Fatalf("the tap for an opted-in recipient: %+v %v", l, err)
	}
	if _, err := w.svc.RecipientLink(ctx, biz, camp.ID, uuid.New()); code(err) != "broadcast_not_found" {
		t.Fatalf("unknown recipient: %v", err)
	}

	// A pending row for a customer who is not opted in (a Send racing a stop leaves such a row) is skipped, and the
	// campaign still finishes once the opted-in recipient is marked sent.
	w.exec(t, biz, `insert into broadcast_recipients (id, business_id, campaign_id, customer_id) values ($1, $2, $3, $4)`, uuid.New(), biz, camp.ID, late)
	if _, err := w.svc.MarkSent(ctx, biz, camp.ID, recs[ani].ID, w.by); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.svc.Campaign(ctx, biz, camp.ID); got.Status != api.CampaignDone || got.Stats.Pending != 0 {
		t.Fatalf("campaign %s with %d pending, want done with none", got.Status, got.Stats.Pending)
	}
	if n := w.count(t, biz, `select count(*) from broadcast_recipients where customer_id = $1 and status = 'skipped' and skip_reason = 'no_consent'`, late); n != 1 {
		t.Fatalf("the unconsented pending row was not skipped (%d)", n)
	}
}
