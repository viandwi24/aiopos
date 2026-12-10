//go:build integration

package main

// MOD-10 (docs/specs/modules/crm-broadcast.md): consent, segments, campaigns, the worker, the signed webhook and
// isolation between businesses as pos_app. Real Postgres, through the service main.go builds.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/broadcast"
	"pos/api/internal/modules/broadcast/api"
	"pos/api/internal/modules/broadcast/provider"
	"pos/api/internal/platform/tenant"
)

var broadcastSecret = []byte("test-secret-not-real")

// linkRing builds a link key ring for a test (secrets are 32 bytes; none is real).
func linkRing(t *testing.T, id, secret string, retired map[string][]byte) broadcast.KeyRing {
	t.Helper()
	r, err := broadcast.NewKeyRing(id, []byte(secret), retired)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const (
	testLinkSecret1 = "link-secret-one-link-secret-one-1234"
	testLinkSecret2 = "link-secret-two-link-secret-two-1234"
)

type broadcastWorld struct {
	*salesWorld
	svc   *broadcast.Service
	found *foundation
	mock  provider.Mock
	clock time.Time
	mu    sync.Mutex
	by    api.Actor
}

func newBroadcastWorld(t *testing.T) *broadcastWorld {
	t.Helper()
	w := newSalesWorld(t)
	bw := &broadcastWorld{salesWorld: w, mock: provider.Mock{Secret: broadcastSecret}, clock: time.Now().UTC()}
	found, err := newFoundation(tenant.New(w.d.App), nil)
	if err != nil {
		t.Fatal(err)
	}
	bw.mock.Now = bw.now
	bw.found = found
	bw.svc = bw.serviceWith(t, linkRing(t, "k1", testLinkSecret1, nil))
	return bw
}

// serviceWith is a service over the same database with another link key ring (a rotation).
func (w *broadcastWorld) serviceWith(t *testing.T, keys broadcast.KeyRing) *broadcast.Service {
	t.Helper()
	return broadcast.NewService(tenant.New(w.d.App), w.found.Modules, broadcast.Options{
		Provider: w.mock, LinkKeys: keys, WebBaseURL: "https://web.test", Now: w.now,
	})
}

func (w *broadcastWorld) now() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.clock
}

func (w *broadcastWorld) advance(d time.Duration) {
	w.mu.Lock()
	w.clock = w.clock.Add(d)
	w.mu.Unlock()
}

// customer inserts a customer with a phone (empty = none) and returns its id.
func (w *broadcastWorld) customer(t *testing.T, biz uuid.UUID, name, phone string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	var p any
	if phone != "" {
		p = phone
	}
	w.exec(t, biz, `insert into customers (id, business_id, name, phone, created_at) values ($1, $2, $3, $4, now())`, id, biz, name, p)
	return id
}

func (w *broadcastWorld) optIn(t *testing.T, biz, cust uuid.UUID) {
	t.Helper()
	if _, err := w.svc.RecordConsent(context.Background(), biz, cust, api.ActionOptIn, w.by); err != nil {
		t.Fatalf("opt in: %v", err)
	}
}

// buy pays one standard order (Rp55.500) of the customer, closed daysAgo days ago.
func (w *broadcastWorld) buy(t *testing.T, sh tenantShop, cust uuid.UUID, daysAgo int) uuid.UUID {
	t.Helper()
	s := sh.sale()
	at := w.now().AddDate(0, 0, -daysAgo).Format(time.RFC3339Nano)
	s.order["customer_id"] = cust
	s.order["closed_at"], s.order["created_at"] = at, at
	for _, l := range s.lines {
		l["created_at"] = at
	}
	for _, p := range s.payments {
		p["created_at"] = at
	}
	want(t, w.push(t, sh, sh.cashier, s), syncapi.Applied, "")
	return s.id()
}

func (w *broadcastWorld) campaign(t *testing.T, biz uuid.UUID, mode string, seg api.Segment, sched *time.Time) api.Campaign {
	t.Helper()
	id, _ := uuid.NewV7()
	c, err := w.svc.CreateCampaign(context.Background(), biz, api.CampaignInput{
		ID: id, Name: "Promo", Body: "Halo {nama}, ada promo di {usaha}", Segment: seg, Mode: mode, ScheduledAt: sched,
	}, w.by)
	if err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	return c
}

func (w *broadcastWorld) recipients(t *testing.T, biz, camp uuid.UUID) map[uuid.UUID]api.Recipient {
	t.Helper()
	page, err := w.svc.Recipients(context.Background(), biz, camp, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	out := map[uuid.UUID]api.Recipient{}
	for _, r := range page.Items {
		out[r.CustomerID] = r
	}
	return out
}

func (w *broadcastWorld) event(t *testing.T, ref, typ string, sign bool) error {
	t.Helper()
	body, _ := json.Marshal(provider.MockNotification{EventID: uuid.NewString(), Type: typ, ProviderRef: ref, OccurredAt: w.now()})
	h := http.Header{}
	sig := w.mock.Sign(body, w.now())
	if !sign {
		sig = strings.Replace(sig, "v1=", "v1=00", 1)
	}
	h.Set(provider.MockSignatureHeader, sig)
	return w.svc.HandleWebhook(context.Background(), provider.MockCode, h, body)
}

// appCount counts as pos_app (the runtime role, RLS applies) inside the business.
func (w *broadcastWorld) appCount(t *testing.T, biz uuid.UUID, q string) (n int) {
	t.Helper()
	if err := tenant.New(w.d.App).ReadTx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, q).Scan(&n)
	}); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func (w *broadcastWorld) providerRef(t *testing.T, biz, rec uuid.UUID) string {
	t.Helper()
	var ref string
	if err := tenant.New(w.d.App).ReadTx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select coalesce(provider_ref, '') from broadcast_recipients where id = $1`, rec).Scan(&ref)
	}); err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestBroadcastConsentRules(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	withPhone := w.customer(t, biz, "Sari", "081234567890")
	noPhone := w.customer(t, biz, "Tanpa HP", "")

	got, err := w.svc.Consent(ctx, biz, withPhone)
	if err != nil || got.Status != api.StatusNone || !got.HasPhone || got.WaOptInLink == nil || !strings.HasPrefix(got.OptInLink, "https://web.test/promo/") {
		t.Fatalf("fresh consent: %+v %v", got, err)
	}
	if _, err := w.svc.RecordConsent(ctx, biz, noPhone, api.ActionOptIn, w.by); code(err) != "broadcast_customer_phone_missing" {
		t.Fatalf("opt in without a phone: %v", err)
	}
	c, err := w.svc.RecordConsent(ctx, biz, withPhone, api.ActionOptIn, w.by)
	if err != nil || c.Status != api.StatusOptedIn || c.Source == nil || *c.Source != api.SourceStaff || len(c.History) != 1 {
		t.Fatalf("opt in: %+v %v", c, err)
	}
	// The same state again writes no new history.
	if c, _ = w.svc.RecordConsent(ctx, biz, withPhone, api.ActionOptIn, w.by); len(c.History) != 1 {
		t.Fatalf("a repeat wrote history: %+v", c.History)
	}
	if c, _ = w.svc.RecordConsent(ctx, biz, withPhone, api.ActionOptOut, w.by); c.Status != api.StatusOptedOut || len(c.History) != 2 {
		t.Fatalf("opt out: %+v", c)
	}
	// The wording snapshot of the agreement is kept.
	if n := w.count(t, biz, `select count(*) from broadcast_consent_events where kind = 'opt_in' and wording_snapshot like '%Kopi%'`); n != 1 {
		t.Fatalf("snapshot rows = %d", n)
	}
	if _, err := w.svc.RecordConsent(ctx, biz, withPhone, "maybe", w.by); code(err) != "broadcast_invalid" {
		t.Fatalf("bad action: %v", err)
	}

	// Public link: forged tokens look like any other bad link; the real one works and stops at once.
	for _, bad := range []string{"", "x", "k1." + uuid.NewString() + "." + uuid.NewString() + ".00"} {
		if _, err := w.svc.PublicConsent(ctx, bad); code(err) != "broadcast_link_invalid" {
			t.Fatalf("forged token %q: %v", bad, err)
		}
	}
	token := strings.TrimPrefix(got.OptInLink, "https://web.test/promo/")
	pc, err := w.svc.PublicConsentChange(ctx, token, api.ActionOptIn)
	if err != nil || pc.Status != api.StatusOptedIn || pc.BusinessName != "Kopi" {
		t.Fatalf("opt in by link: %+v %v", pc, err)
	}
	if pc, err = w.svc.PublicConsentChange(ctx, token, api.ActionOptOut); err != nil || pc.Status != api.StatusOptedOut {
		t.Fatalf("opt out by link: %+v %v", pc, err)
	}
	// A token of business a never reaches business b.
	other := linkRing(t, "k1", testLinkSecret1, nil).MakeToken(w.b.biz, withPhone)
	if _, err := w.svc.PublicConsent(ctx, other); code(err) != "broadcast_link_invalid" {
		t.Fatalf("a customer of another business: %v", err)
	}
	// Module off: the link stops working, the data stays.
	found, _ := newFoundation(tenant.New(w.d.App), nil)
	if _, err := found.Modules.Disable(ctx, biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.PublicConsent(ctx, token); code(err) != "broadcast_link_invalid" {
		t.Fatalf("module off: %v", err)
	}
	if _, err := w.svc.Summary(ctx, biz); code(err) != "module_not_active" {
		t.Fatalf("module off summary: %v", err)
	}
}

func TestBroadcastSegments(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	recent := w.customer(t, biz, "Recent", "081111111111")
	old := w.customer(t, biz, "Lama", "082222222222")
	never := w.customer(t, biz, "Belum Beli", "083333333333")
	big := w.customer(t, biz, "Besar", "084444444444")
	notAsked := w.customer(t, biz, "Belum Ditanya", "085555555555")
	for _, c := range []uuid.UUID{recent, old, never, big} {
		w.optIn(t, biz, c)
	}
	w.buy(t, w.a, recent, 3)
	w.buy(t, w.a, old, 90)
	w.buy(t, w.a, big, 6)
	bigOrder := w.buy(t, w.a, big, 5) // two orders of Rp55.500: Rp111.000 in all
	w.buy(t, w.a, notAsked, 2)
	w.buy(t, w.a, notAsked, 1)
	w.exec(t, biz, `insert into receivables (id, business_id, customer_id, order_id, amount, due_date, created_by, created_at)
		values ($1, $2, $3, $4, 1000, current_date, $5, now())`, uuid.New(), biz, big, bigOrder, w.a.cashier)

	days := func(n int) *int { return &n }
	spend := func(n int64) *int64 { return &n }
	for name, tc := range map[string]struct {
		seg      api.Segment
		eligible int64
		matching int64
	}{
		"everyone opted in":   {api.Segment{}, 4, 5},
		"visited within 30":   {api.Segment{VisitedWithinDays: days(30)}, 2, 3},
		"not visited in 30":   {api.Segment{NotVisitedWithinDays: days(30)}, 2, 2},
		"spent at least 100k": {api.Segment{MinSpend: spend(100000)}, 1, 2},
		"has kasbon":          {api.Segment{HasKasbon: true}, 1, 1},
		"recent and big":      {api.Segment{VisitedWithinDays: days(30), MinSpend: spend(100000), HasKasbon: true}, 1, 1},
	} {
		got, err := w.svc.PreviewSegment(ctx, biz, tc.seg)
		if err != nil || got.Eligible != tc.eligible || got.Matching != tc.matching {
			t.Errorf("%s: %+v %v, want eligible %d matching %d", name, got, err, tc.eligible, tc.matching)
		}
	}
	// A preview makes nothing.
	if n := w.count(t, biz, `select count(*) from broadcast_recipients`); n != 0 {
		t.Fatalf("preview made %d recipients", n)
	}
	if _, err := w.svc.PreviewSegment(ctx, biz, api.Segment{VisitedWithinDays: days(5), NotVisitedWithinDays: days(5)}); code(err) != "broadcast_invalid" {
		t.Fatalf("both day filters: %v", err)
	}
}

func TestBroadcastNeverSendsWithoutConsent(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	yes := w.customer(t, biz, "Setuju", "081111111111")
	never := w.customer(t, biz, "Belum Ditanya", "082222222222")
	out := w.customer(t, biz, "Berhenti", "083333333333")
	late := w.customer(t, biz, "Berhenti Kemudian", "084444444444")
	for _, c := range []uuid.UUID{yes, out, late} {
		w.optIn(t, biz, c)
	}
	if _, err := w.svc.RecordConsent(ctx, biz, out, api.ActionOptOut, w.by); err != nil {
		t.Fatal(err)
	}

	camp := w.campaign(t, biz, api.ModeMock, api.Segment{}, nil)
	sent, err := w.svc.Send(ctx, biz, camp.ID, w.by)
	if err != nil || sent.Status != api.CampaignSending || sent.Stats.Total != 2 {
		t.Fatalf("send: %+v %v", sent, err)
	}
	recs := w.recipients(t, biz, camp.ID)
	if _, ok := recs[never]; ok {
		t.Fatal("a customer who never opted in became a recipient")
	}
	if _, ok := recs[out]; ok {
		t.Fatal("an opted-out customer became a recipient")
	}

	// Opting out after the recipients exist stops the pending message at once, before the worker runs.
	if _, err := w.svc.RecordConsent(ctx, biz, late, api.ActionOptOut, w.by); err != nil {
		t.Fatal(err)
	}
	if r := w.recipients(t, biz, camp.ID)[late]; r.Status != api.RecipientSkipped || r.SkipReason == nil || *r.SkipReason != api.SkipOptedOut {
		t.Fatalf("pending after opt-out: %+v", r)
	}
	n, err := w.svc.RunWorker(ctx)
	if err != nil || n != 1 {
		t.Fatalf("worker sent %d (%v), want 1", n, err)
	}
	recs = w.recipients(t, biz, camp.ID)
	if recs[yes].Status != api.RecipientSent || recs[late].Status != api.RecipientSkipped {
		t.Fatalf("statuses: yes=%s late=%s", recs[yes].Status, recs[late].Status)
	}
	if got, _ := w.svc.Campaign(ctx, biz, camp.ID); got.Status != api.CampaignDone {
		t.Fatalf("campaign status %s, want done", got.Status)
	}

	// Even a recipient row made while the customer was opted in is not sent if the consent row is gone wrong:
	// the worker checks consent again. Simulate a pending row whose customer is not opted in.
	camp2 := w.campaign(t, biz, api.ModeMock, api.Segment{}, nil)
	if _, err := w.svc.Send(ctx, biz, camp2.ID, w.by); err != nil {
		t.Fatal(err)
	}
	w.exec(t, biz, `insert into broadcast_recipients (id, business_id, campaign_id, customer_id) values ($1, $2, $3, $4)`, uuid.New(), biz, camp2.ID, never)
	if _, err := w.svc.RunWorker(ctx); err != nil {
		t.Fatal(err)
	}
	if r := w.recipients(t, biz, camp2.ID)[never]; r.Status != api.RecipientSkipped || r.SkipReason == nil || *r.SkipReason != api.SkipNoConsent {
		t.Fatalf("a pending row without consent was not skipped: %+v", r)
	}
	if n := w.count(t, biz, `select count(*) from broadcast_recipients where customer_id = $1 and provider_ref is not null`, never); n != 0 {
		t.Fatal("a message went to a customer without consent")
	}
}

func TestBroadcastSendIsIdempotentAndRateLimited(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	const total = broadcast.SendPerRun + 5
	for i := 0; i < total; i++ {
		w.optIn(t, biz, w.customer(t, biz, fmt.Sprintf("Pelanggan %d", i), fmt.Sprintf("0812000%05d", i)))
	}
	camp := w.campaign(t, biz, api.ModeMock, api.Segment{}, nil)
	for i := 0; i < 3; i++ { // a double click, a retry
		if c, err := w.svc.Send(ctx, biz, camp.ID, w.by); err != nil || c.Stats.Total != total {
			t.Fatalf("send #%d: %+v %v", i, c, err)
		}
	}
	// Two workers at once: nobody is sent twice, and one pass sends at most SendPerRun per campaign.
	var wg sync.WaitGroup
	counts := make([]int, 2)
	for i := range counts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := w.svc.RunWorker(ctx)
			if err != nil {
				t.Errorf("worker: %v", err)
			}
			counts[i] = n
		}()
	}
	wg.Wait()
	if got := counts[0] + counts[1]; got < broadcast.SendPerRun || got > 2*broadcast.SendPerRun {
		t.Fatalf("two passes sent %d, want between %d and %d", got, broadcast.SendPerRun, 2*broadcast.SendPerRun)
	}
	for { // drain
		n, err := w.svc.RunWorker(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	if sent := w.count(t, biz, `select count(*) from broadcast_recipients where status = 'sent'`); sent != total {
		t.Fatalf("sent rows = %d, want %d", sent, total)
	}
	if refs := w.count(t, biz, `select count(distinct provider_ref) from broadcast_recipients`); refs != total {
		t.Fatalf("distinct provider refs = %d, want %d (a message went twice)", refs, total)
	}
	if rows := w.count(t, biz, `select count(*) from broadcast_recipients`); rows != total {
		t.Fatalf("recipient rows = %d", rows)
	}
	if got, _ := w.svc.Campaign(ctx, biz, camp.ID); got.Status != api.CampaignDone {
		t.Fatalf("status %s", got.Status)
	}
}

func TestBroadcastScheduled(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	stay := w.customer(t, biz, "Tetap", "081111111111")
	leave := w.customer(t, biz, "Pergi", "082222222222")
	w.optIn(t, biz, stay)
	w.optIn(t, biz, leave)

	past := w.now().Add(-time.Hour)
	if _, err := w.svc.CreateCampaign(ctx, biz, api.CampaignInput{ID: uuid.New(), Name: "x", Body: "y", Mode: api.ModeMock, ScheduledAt: &past}, w.by); code(err) != "broadcast_invalid" {
		t.Fatalf("a schedule in the past: %v", err)
	}
	soon := w.now().Add(time.Hour)
	if _, err := w.svc.CreateCampaign(ctx, biz, api.CampaignInput{ID: uuid.New(), Name: "x", Body: "y", Mode: api.ModeManual, ScheduledAt: &soon}, w.by); code(err) != "broadcast_invalid" {
		t.Fatalf("a schedule in manual mode: %v", err)
	}
	camp := w.campaign(t, biz, api.ModeMock, api.Segment{}, &soon)
	c, err := w.svc.Send(ctx, biz, camp.ID, w.by)
	if err != nil || c.Status != api.CampaignScheduled || c.Stats.Total != 0 {
		t.Fatalf("schedule: %+v %v", c, err)
	}
	if n, _ := w.svc.RunWorker(ctx); n != 0 {
		t.Fatalf("the worker sent %d before the time", n)
	}
	// One customer stops before it is due: the segment is read when it is due, so they are not in it.
	if _, err := w.svc.RecordConsent(ctx, biz, leave, api.ActionOptOut, w.by); err != nil {
		t.Fatal(err)
	}
	w.advance(2 * time.Hour)
	if n, err := w.svc.RunWorker(ctx); err != nil || n != 1 {
		t.Fatalf("due pass sent %d (%v), want 1", n, err)
	}
	recs := w.recipients(t, biz, camp.ID)
	if len(recs) != 1 || recs[stay].Status != api.RecipientSent {
		t.Fatalf("recipients: %+v", recs)
	}

	// Cancel: pending is skipped, nothing more is sent.
	camp2 := w.campaign(t, biz, api.ModeMock, api.Segment{}, nil)
	if _, err := w.svc.Send(ctx, biz, camp2.ID, w.by); err != nil {
		t.Fatal(err)
	}
	if c, err := w.svc.Cancel(ctx, biz, camp2.ID, w.by); err != nil || c.Status != api.CampaignCancelled || c.Stats.Skipped != 1 {
		t.Fatalf("cancel: %+v %v", c, err)
	}
	if n, _ := w.svc.RunWorker(ctx); n != 0 {
		t.Fatalf("a cancelled campaign sent %d", n)
	}
	if _, err := w.svc.Send(ctx, biz, camp2.ID, w.by); code(err) != "broadcast_not_draft" {
		t.Fatalf("send after cancel: %v", err)
	}
}

func TestBroadcastManualMode(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	a := w.customer(t, biz, "Ani", "081234567890")
	b := w.customer(t, biz, "Budi", "081234567891")
	w.optIn(t, biz, a)
	w.optIn(t, biz, b)
	camp := w.campaign(t, biz, api.ModeManual, api.Segment{}, nil)
	if _, err := w.svc.Send(ctx, biz, camp.ID, w.by); err != nil {
		t.Fatal(err)
	}
	if n, _ := w.svc.RunWorker(ctx); n != 0 {
		t.Fatalf("the worker touched a manual campaign: %d", n)
	}
	recs := w.recipients(t, biz, camp.ID)
	link := recs[a].WaLink
	if link == nil || !strings.HasPrefix(*link, "https://wa.me/6281234567890?text=Halo%20Ani%2C%20ada%20promo%20di%20Kopi") ||
		!strings.Contains(*link, "web.test%2Fpromo%2F") {
		t.Fatalf("wa link: %v", link)
	}
	// Budi stops: no link for him any more, and he is not left pending.
	if _, err := w.svc.RecordConsent(ctx, biz, b, api.ActionOptOut, w.by); err != nil {
		t.Fatal(err)
	}
	if r := w.recipients(t, biz, camp.ID)[b]; r.WaLink != nil || r.Status != api.RecipientSkipped {
		t.Fatalf("an opted-out recipient: %+v", r)
	}
	if _, err := w.svc.MarkSent(ctx, biz, camp.ID, recs[b].ID, w.by); err != nil {
		t.Fatal(err)
	}
	if r := w.recipients(t, biz, camp.ID)[b]; r.Status != api.RecipientSkipped {
		t.Fatalf("marking an opted-out recipient sent changed it to %s", r.Status)
	}
	for i := 0; i < 2; i++ { // twice changes nothing
		if r, err := w.svc.MarkSent(ctx, biz, camp.ID, recs[a].ID, w.by); err != nil || r.Status != api.RecipientSent {
			t.Fatalf("mark sent: %+v %v", r, err)
		}
	}
	if got, _ := w.svc.Campaign(ctx, biz, camp.ID); got.Status != api.CampaignDone {
		t.Fatalf("status %s, want done", got.Status)
	}
	if r := w.recipients(t, biz, camp.ID)[a]; r.WaLink != nil {
		t.Fatal("a sent recipient still has a link")
	}
}

func TestBroadcastWebhook(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	biz := w.a.biz
	a := w.customer(t, biz, "Ani", "081234567890")
	b := w.customer(t, biz, "Budi", "081234567891")
	w.optIn(t, biz, a)
	w.optIn(t, biz, b)
	camp := w.campaign(t, biz, api.ModeMock, api.Segment{}, nil)
	if _, err := w.svc.Send(ctx, biz, camp.ID, w.by); err != nil {
		t.Fatal(err)
	}
	if n, err := w.svc.RunWorker(ctx); err != nil || n != 2 {
		t.Fatalf("worker: %d %v", n, err)
	}
	recs := w.recipients(t, biz, camp.ID)
	refA, refB := w.providerRef(t, biz, recs[a].ID), w.providerRef(t, biz, recs[b].ID)
	status := func(c uuid.UUID) string { return w.recipients(t, biz, camp.ID)[c].Status }

	// A bad or forged signature leaves nothing.
	if err := w.event(t, refA, provider.EventDelivered, false); code(err) != "invalid_signature" {
		t.Fatalf("bad signature: %v", err)
	}
	if status(a) != api.RecipientSent {
		t.Fatalf("a bad signature moved the status to %s", status(a))
	}
	if err := w.svc.HandleWebhook(ctx, provider.MockCode, http.Header{}, []byte(`{}`)); code(err) != "invalid_signature" {
		t.Fatalf("no signature: %v", err)
	}
	if err := w.svc.HandleWebhook(ctx, "other", http.Header{}, []byte(`{}`)); code(err) != "provider_off" {
		t.Fatalf("other provider: %v", err)
	}
	// An unknown reference is a 404 and changes nothing.
	if err := w.event(t, "mock-unknown", provider.EventDelivered, true); code(err) != "unknown_message" {
		t.Fatalf("unknown ref: %v", err)
	}
	// Statuses only move forward; a replay is harmless.
	for _, step := range []struct{ typ, want string }{
		{provider.EventDelivered, api.RecipientDelivered}, {provider.EventDelivered, api.RecipientDelivered},
		{provider.EventRead, api.RecipientRead}, {provider.EventDelivered, api.RecipientRead}, {provider.EventFailed, api.RecipientRead},
	} {
		if err := w.event(t, refA, step.typ, true); err != nil {
			t.Fatalf("%s: %v", step.typ, err)
		}
		if got := status(a); got != step.want {
			t.Fatalf("after %s: %s, want %s", step.typ, got, step.want)
		}
	}
	if err := w.event(t, refB, provider.EventFailed, true); err != nil || status(b) != api.RecipientFailed {
		t.Fatalf("failed: %v %s", err, status(b))
	}

	// STOP: the customer is opted out at once, from the message reference only.
	if err := w.event(t, refA, provider.EventStop, true); err != nil {
		t.Fatal(err)
	}
	c, _ := w.svc.Consent(ctx, biz, a)
	if c.Status != api.StatusOptedOut || c.Source == nil || *c.Source != api.SourceStopReply {
		t.Fatalf("after STOP: %+v", c)
	}
	// A later campaign does not reach them.
	camp2 := w.campaign(t, biz, api.ModeMock, api.Segment{}, nil)
	if got, err := w.svc.Send(ctx, biz, camp2.ID, w.by); err != nil || got.Stats.Total != 1 {
		t.Fatalf("second campaign: %+v %v", got, err)
	}
	// The admin simulator goes through the same path.
	if err := w.svc.Simulate(ctx, biz, recs[b].ID, provider.EventRead); err != nil {
		t.Fatalf("simulate: %v", err)
	}
	if err := w.svc.Simulate(ctx, w.b.biz, recs[b].ID, provider.EventRead); code(err) != "broadcast_not_found" {
		t.Fatalf("simulate across businesses: %v", err)
	}
}

func TestBroadcastIsolation(t *testing.T) {
	w := newBroadcastWorld(t)
	ctx := context.Background()
	a, b := w.a.biz, w.b.biz
	cust := w.customer(t, a, "Ani", "081234567890")
	w.optIn(t, a, cust)
	camp := w.campaign(t, a, api.ModeMock, api.Segment{}, nil)
	if _, err := w.svc.Send(ctx, a, camp.ID, w.by); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.RunWorker(ctx); err != nil {
		t.Fatal(err)
	}

	// Business b sees and changes nothing of a's.
	if _, err := w.svc.Campaign(ctx, b, camp.ID); code(err) != "broadcast_not_found" {
		t.Fatalf("campaign of another business: %v", err)
	}
	if _, err := w.svc.Send(ctx, b, camp.ID, w.by); code(err) != "broadcast_not_found" {
		t.Fatalf("send of another business: %v", err)
	}
	if _, err := w.svc.Consent(ctx, b, cust); code(err) != "broadcast_not_found" {
		t.Fatalf("consent of another business: %v", err)
	}
	if _, err := w.svc.RecordConsent(ctx, b, cust, api.ActionOptOut, w.by); code(err) != "broadcast_not_found" {
		t.Fatalf("opt out across businesses: %v", err)
	}
	if list, err := w.svc.Campaigns(ctx, b); err != nil || len(list) != 0 {
		t.Fatalf("list of b: %v %v", list, err)
	}
	// The tables themselves, as pos_app inside b: zero rows, and no write lands in a.
	for _, table := range []string{"broadcast_settings", "broadcast_consents", "broadcast_consent_events", "broadcast_campaigns", "broadcast_recipients"} {
		if n := w.appCount(t, b, "select count(*) from "+table); n != 0 {
			t.Errorf("%s: business b sees %d rows of a", table, n)
		}
	}
	err := tenant.New(w.d.App).Tx(ctx, b, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into broadcast_consents (business_id, customer_id, status, source) values ($1, $2, 'opted_in', 'staff')`, a, cust)
		return err
	})
	if err == nil {
		t.Fatal("business b wrote a consent row into a")
	}
	// Without a business, pos_app sees nothing but the one lookup answer.
	if err := tenant.New(w.d.App).GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from broadcast_recipients`).Scan(&n); err != nil || n != 0 {
			return fmt.Errorf("global read: %d rows, %v", n, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
