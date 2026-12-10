//go:build integration

package sync_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

func (w *world) revoked(d api.Device) api.Device { d.Revoked = true; return d }

func (w *world) held(t *testing.T, d api.Device) []api.Held {
	t.Helper()
	// Every held mutation, page by page.
	var all []api.Held
	var after *uuid.UUID
	for {
		page, err := w.svc.ListHeld(context.Background(), d, after, 0)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, page.Items...)
		if page.NextCursor == nil {
			return all
		}
		after = page.NextCursor
	}
}

func (w *world) resolve(t *testing.T, d api.Device, accept bool, ids ...uuid.UUID) []api.Result {
	t.Helper()
	return w.resolved(t, d, accept, ids...).Results
}

func (w *world) resolved(t *testing.T, d api.Device, accept bool, ids ...uuid.UUID) api.Resolved {
	t.Helper()
	out, err := w.svc.ResolveHeld(context.Background(), d, ids, accept, uuid.Nil)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	return out
}

func TestRevokedDevicePushIsHeldNotApplied(t *testing.T) {
	w := newWorld(t)
	rd := w.revoked(w.d)
	a, b := mut(1, "order.complete", `{}`), mut(2, "order.complete", `{"review":true}`)

	res := w.push(t, rd, a, b)
	want(t, res[0], api.NeedsReview, api.CodeDeviceRevoked)
	want(t, res[1], api.NeedsReview, api.CodeDeviceRevoked)
	if n := w.count(t, `select count(*) from change_log where entity_id in ($1, $2)`, a.ID, b.ID); n != 0 {
		t.Fatalf("a held mutation had a domain effect (%d changes)", n)
	}
	if n := w.count(t, `select count(*) from sync_receipts where mutation_id in ($1, $2) and result = 'needs_review' and error_code = 'device_revoked' and from_revoked_device`, a.ID, b.ID); n != 2 {
		t.Fatalf("receipts marked held = %d, want 2", n)
	}

	// A resend of a held mutation is the same answer and keeps one copy.
	want(t, w.push(t, rd, a)[0], api.Duplicate, "")
	if n := w.count(t, `select count(*) from sync_held_mutations where device_id = $1`, w.d.ID); n != 2 {
		t.Fatalf("held rows = %d, want 2", n)
	}

	hs := w.held(t, w.d)
	if len(hs) != 2 || hs[0].MutationID != a.ID || hs[1].MutationID != b.ID || string(hs[0].Payload) != `{}` || hs[0].Type != "order.complete" {
		t.Fatalf("held list = %+v", hs)
	}
	// Another business sees nothing of it.
	if hs := w.held(t, w.other); len(hs) != 0 {
		t.Fatalf("held list of another business: %+v", hs)
	}
}

func TestRejectingHeldMutationsIsFinal(t *testing.T) {
	w := newWorld(t)
	rd := w.revoked(w.d)
	a := mut(1, "order.complete", `{}`)
	w.push(t, rd, a)

	rs := w.resolve(t, w.d, false, a.ID)
	want(t, rs[0], api.Rejected, api.CodeRejectedByOwner)
	if n := w.count(t, `select count(*) from change_log where entity_id = $1`, a.ID); n != 0 {
		t.Fatal("a rejected mutation was applied")
	}
	if len(w.held(t, w.d)) != 0 {
		t.Fatal("a rejected mutation is still on the list")
	}
	// The device sends it again: it stays rejected, never applied.
	want(t, w.push(t, rd, a)[0], api.Rejected, api.CodeRejectedByOwner)
	if n := w.count(t, `select count(*) from sync_receipts where mutation_id = $1 and result = 'rejected' and error_code = 'rejected_by_owner'`, a.ID); n != 1 {
		t.Fatal("the receipt does not say rejected_by_owner")
	}
	// Deciding again changes nothing, and accepting after a reject cannot bring it back.
	want(t, w.resolve(t, w.d, false, a.ID)[0], api.Duplicate, "")
	want(t, w.resolve(t, w.d, true, a.ID)[0], api.Duplicate, "")
	if n := w.count(t, `select count(*) from change_log where entity_id = $1`, a.ID); n != 0 {
		t.Fatal("a rejected mutation came back by accept")
	}
}

func TestAcceptingAppliesExactlyOnce(t *testing.T) {
	w := newWorld(t)
	rd := w.revoked(w.d)
	a, b := mut(1, "order.complete", `{}`), mut(2, "order.complete", `{"review":true}`)
	w.push(t, rd, a, b)

	rs := w.resolve(t, w.d, true) // no ids: everything held, oldest first
	want(t, rs[0], api.Applied, "")
	want(t, rs[1], api.NeedsReview, "total_mismatch") // the normal rules still judge the content
	for i := 0; i < 3; i++ {
		for _, r := range w.resolve(t, w.d, true, a.ID, b.ID) {
			want(t, r, api.Duplicate, "")
		}
	}
	for _, m := range []api.Mutation{a, b} {
		if n := w.count(t, `select count(*) from change_log where entity_id = $1`, m.ID); n != 1 {
			t.Fatalf("an accepted mutation ran %d times, want 1", n)
		}
	}
	if len(w.held(t, w.d)) != 0 {
		t.Fatal("accepted mutations are still held")
	}
	// A resend from the device is a duplicate, not a second run.
	want(t, w.push(t, rd, a)[0], api.Duplicate, "")
	if n := w.count(t, `select count(*) from change_log where entity_id = $1`, a.ID); n != 1 {
		t.Fatal("a resend after accept ran it again")
	}
}

func TestAcceptingABadMutationRefusesIt(t *testing.T) {
	w := newWorld(t)
	bad := mut(1, "order.complete", `{"fail":"invalid"}`)
	w.push(t, w.revoked(w.d), bad)
	want(t, w.resolve(t, w.d, true, bad.ID)[0], api.Rejected, "total_invalid")
	if len(w.held(t, w.d)) != 0 || w.count(t, `select count(*) from sync_held_mutations where mutation_id = $1 and status = 'rejected'`, bad.ID) != 1 {
		t.Fatal("a refused mutation is not marked rejected")
	}
}

func TestResolvingChecksTheDeviceAndTheBusiness(t *testing.T) {
	w := newWorld(t)
	a := mut(1, "order.complete", `{}`)
	w.push(t, w.revoked(w.d), a)

	// The other business cannot name our mutation: it is not found there, and nothing changed.
	_, err := w.svc.ResolveHeld(context.Background(), w.other, []uuid.UUID{a.ID}, true, uuid.Nil)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Kind() != apperr.KindNotFound {
		t.Fatalf("err = %v, want not found", err)
	}
	if _, err := w.svc.ResolveHeld(context.Background(), w.d, []uuid.UUID{uuid.New()}, true, uuid.Nil); err == nil {
		t.Fatal("an unknown mutation id was accepted")
	}
	if len(w.held(t, w.d)) != 1 || w.count(t, `select count(*) from change_log where entity_id = $1`, a.ID) != 0 {
		t.Fatal("a refused resolve changed something")
	}
}

func TestResolvingWithoutIdsDecidesOneBatch(t *testing.T) {
	w := newWorld(t)
	rd := w.revoked(w.d)
	total := api.MaxBatch + 5
	ms := make([]api.Mutation, total)
	for i := range ms {
		ms[i] = mut(int64(i+1), "order.complete", `{}`)
	}
	w.push(t, rd, ms[:api.MaxBatch]...)
	w.push(t, rd, ms[api.MaxBatch:]...)
	if n := len(w.held(t, w.d)); n != total {
		t.Fatalf("held = %d, want %d", n, total)
	}

	// Reject: the oldest batch goes, the five newest stay held and are counted.
	out := w.resolved(t, w.d, false)
	if len(out.Results) != api.MaxBatch || out.Remaining != 5 {
		t.Fatalf("first call: %d results, remaining %d", len(out.Results), out.Remaining)
	}
	left := w.held(t, w.d)
	if len(left) != 5 || left[0].DeviceSeq != int64(api.MaxBatch+1) {
		t.Fatalf("left %d held, first seq %d: the oldest should have been decided first", len(left), left[0].DeviceSeq)
	}
	out = w.resolved(t, w.d, false)
	if len(out.Results) != 5 || out.Remaining != 0 {
		t.Fatalf("second call: %d results, remaining %d", len(out.Results), out.Remaining)
	}
	out = w.resolved(t, w.d, false)
	if len(out.Results) != 0 || out.Remaining != 0 {
		t.Fatalf("third call: %d results, remaining %d", len(out.Results), out.Remaining)
	}
}

func TestAcceptingInBatchesAppliesEachOnce(t *testing.T) {
	w := newWorld(t)
	rd := w.revoked(w.d)
	total := api.MaxBatch + 3
	ms := make([]api.Mutation, total)
	for i := range ms {
		ms[i] = mut(int64(i+1), "order.complete", `{}`)
	}
	w.push(t, rd, ms[:api.MaxBatch]...)
	w.push(t, rd, ms[api.MaxBatch:]...)

	if out := w.resolved(t, w.d, true); len(out.Results) != api.MaxBatch || out.Remaining != 3 {
		t.Fatalf("first call: %d results, remaining %d", len(out.Results), out.Remaining)
	}
	if out := w.resolved(t, w.d, true); len(out.Results) != 3 || out.Remaining != 0 {
		t.Fatalf("second call: %d results, remaining %d", len(out.Results), out.Remaining)
	}
	for _, m := range ms {
		if n := w.count(t, `select count(*) from change_log where entity_id = $1`, m.ID); n != 1 {
			t.Fatalf("mutation %d ran %d times, want 1", m.DeviceSeq, n)
		}
	}
}

func TestHeldListIsPagedByCursor(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	rd := w.revoked(w.d)
	var ids []uuid.UUID
	for i := int64(1); i <= 8; i++ {
		m := mut(i, "order.complete", `{}`)
		ids = append(ids, m.ID)
		w.push(t, rd, m)
	}
	// A sibling device of the same business and a device of another business hold one each; they
	// must never show up.
	sibling := w.d
	sibling.ID = uuid.New()
	sibMut, otherMut := mut(1, "order.complete", `{}`), mut(1, "order.complete", `{}`)
	w.push(t, w.revoked(sibling), sibMut)
	w.push(t, w.revoked(w.other), otherMut)

	page := func(after *uuid.UUID, limit int) api.HeldPage {
		t.Helper()
		p, err := w.svc.ListHeld(ctx, w.d, after, limit)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Pages of 3 over 8 held rows: 3, 3, 2, each row once, in device_seq order.
	var got []uuid.UUID
	var after *uuid.UUID
	var sizes []int
	for n := 0; ; n++ {
		if n > 5 {
			t.Fatal("paging does not end")
		}
		p := page(after, 3)
		sizes = append(sizes, len(p.Items))
		for _, h := range p.Items {
			got = append(got, h.MutationID)
		}
		if p.NextCursor == nil {
			break
		}
		if len(p.Items) != 3 {
			t.Fatalf("a page with a next cursor holds %d, want 3", len(p.Items))
		}
		after = p.NextCursor
	}
	if len(got) != 8 || sizes[0] != 3 || sizes[1] != 3 || sizes[2] != 2 {
		t.Fatalf("sizes %v, ids %d, want 3,3,2 of 8", sizes, len(got))
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range got {
		if seen[id] {
			t.Fatalf("%s listed twice", id)
		}
		seen[id] = true
	}
	for _, id := range ids {
		if !seen[id] {
			t.Fatalf("%s never listed", id)
		}
	}
	for i := range ids { // device_seq order
		if got[i] != ids[i] {
			t.Fatalf("position %d is %s, want %s", i, got[i], ids[i])
		}
	}

	// A page that ends exactly at the end has no next cursor.
	if p := page(nil, 8); len(p.Items) != 8 || p.NextCursor != nil {
		t.Fatalf("exact page: %d items, next %v", len(p.Items), p.NextCursor)
	}
	// Default and cap.
	if p := page(nil, 0); len(p.Items) != 8 {
		t.Fatalf("default page: %d", len(p.Items))
	}
	if p := page(nil, 100000); len(p.Items) != 8 {
		t.Fatalf("capped page: %d", len(p.Items))
	}

	// The cursor row decided between two pages: the next page still starts after it.
	first := page(nil, 3)
	w.resolve(t, w.d, false, first.Items[2].MutationID)
	next := page(first.NextCursor, 3)
	if len(next.Items) != 3 || next.Items[0].MutationID != got[3] {
		t.Fatalf("after deciding the cursor row, next page starts at %v, want %s", next.Items, got[3])
	}

	// A cursor that is not a held row of this device is refused, also another device's row.
	for name, c := range map[string]uuid.UUID{"unknown": uuid.New(), "sibling device": sibMut.ID, "other business": otherMut.ID} {
		_, err := w.svc.ListHeld(ctx, w.d, &c, 3)
		var pe *apperr.Error
		if !errors.As(err, &pe) || pe.Kind() != apperr.KindBadRequest {
			t.Fatalf("%s cursor: err = %v, want bad request", name, err)
		}
	}
}

// A held mutation keeps its supervisor approvals (CORE-07): accepting it later hands the handler
// the same approvals the device sent.
func TestHeldMutationKeepsItsApprovals(t *testing.T) {
	w := newWorld(t)
	var got []api.Approval
	w.svc.Register("test.approved", api.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d api.Device, m api.Mutation) (api.Verdict, error) {
		got = m.Approvals
		return api.Verdict{}, nil
	}))
	target := uuid.New()
	a := mut(1, "test.approved", `{}`)
	a.Approvals = []api.Approval{{ID: uuid.New(), Permission: "cash.pay_out", ApproverID: uuid.New(), ApprovedAt: base.Add(-2 * time.Minute).UTC(), TargetID: &target}}
	w.push(t, w.revoked(w.d), a)
	want(t, w.resolve(t, w.d, true, a.ID)[0], api.Applied, "")
	if len(got) != 1 || got[0].ID != a.Approvals[0].ID || got[0].ApproverID != a.Approvals[0].ApproverID ||
		!got[0].ApprovedAt.Equal(a.Approvals[0].ApprovedAt) || got[0].TargetID == nil || *got[0].TargetID != target {
		t.Fatalf("approvals after hold: %+v, sent %+v", got, a.Approvals)
	}
}
