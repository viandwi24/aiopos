//go:build integration

package sync_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

func isCode(err error, code string) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code() == code
}

func (w *world) member(t *testing.T, biz uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.db.Owner.QueryRow(context.Background(), `select id from memberships where business_id = $1 order by id limit 1`, biz).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (w *world) reviews(t *testing.T, biz uuid.UUID, f api.ReviewFilter) api.ReviewPage {
	t.Helper()
	page, err := w.svc.ListReviews(context.Background(), biz, f)
	if err != nil {
		t.Fatalf("list reviews: %v", err)
	}
	return page
}

func TestReviewListsRejectedAndFlaggedWithASummary(t *testing.T) {
	w := newWorld(t)
	order := uuid.New()
	bad := mut(1, "order.complete", `{"fail":"invalid","order":{"id":"`+order.String()+`","number":"K1-0007","total":25000,"label":"Meja Bu Ani"},
		"lines":[{},{}],"payments":[{"method_code":"cash","amount":20000},{"method_code":"qris","amount":10000}],"phone":"08123456789"}`)
	flagged := mut(2, "order.complete", `{"review":true}`)
	fine := mut(3, "order.complete", `{}`)
	unknown := mut(4, "receipt.link", `{"order_id":"`+order.String()+`","token":"AAAAAAAAAAAAAAAAAAAAAA"}`)
	w.push(t, w.d, bad, flagged, fine, unknown)

	page := w.reviews(t, w.d.BusinessID, api.ReviewFilter{})
	if len(page.Items) != 3 || page.OpenCount != 3 {
		t.Fatalf("items = %d, open = %d; want 3 and 3 (applied is not listed)", len(page.Items), page.OpenCount)
	}
	byID := map[uuid.UUID]api.Review{}
	for _, v := range page.Items {
		byID[v.MutationID] = v
		if v.Status != api.ReviewOpen || v.DeviceID != w.d.ID || v.OutletID != w.outlet {
			t.Fatalf("review %+v", v)
		}
	}
	r := byID[bad.ID]
	if r.Result != "rejected" || r.Code != "total_invalid" || r.Summary == nil {
		t.Fatalf("rejected review = %+v", r)
	}
	s := r.Summary
	if s.OrderID == nil || *s.OrderID != order || s.OrderNumber != "K1-0007" || s.Total == nil || *s.Total != 25000 ||
		s.Paid == nil || *s.Paid != 30000 || s.Lines == nil || *s.Lines != 2 || len(s.Methods) != 2 || s.ActorID != bad.ActorID {
		t.Fatalf("summary = %+v", s)
	}
	if byID[flagged.ID].Result != "needs_review" || byID[flagged.ID].Code != "total_mismatch" {
		t.Fatalf("flagged = %+v", byID[flagged.ID])
	}
	// Nothing but whitelisted facts is stored: no token, no phone, no label.
	if n := w.count(t, `select count(*) from sync_receipts where summary::text like '%AAAAAAAA%' or summary::text like '%0812%' or summary::text like '%Bu Ani%'`); n != 0 {
		t.Fatalf("%d summaries copied private payload fields", n)
	}

	// Filters.
	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{Result: "needs_review"}); len(p.Items) != 1 || p.Items[0].MutationID != flagged.ID {
		t.Fatalf("result filter = %+v", p.Items)
	}
	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{Code: "unsupported_type"}); len(p.Items) != 1 || p.Items[0].MutationID != unknown.ID {
		t.Fatalf("code filter = %+v", p.Items)
	}
	other := uuid.New()
	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{DeviceID: &other}); len(p.Items) != 0 {
		t.Fatalf("device filter = %+v", p.Items)
	}
	day := time.Now() // received_at is the database clock
	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{From: &day, To: &day}); len(p.Items) != 3 {
		t.Fatalf("today = %d items, want 3", len(p.Items))
	}
	next := day.AddDate(0, 0, 2)
	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{From: &next}); len(p.Items) != 0 {
		t.Fatalf("tomorrow = %d items, want 0", len(p.Items))
	}

	// Pages by cursor, newest first, without repeats.
	seen := map[uuid.UUID]bool{}
	f := api.ReviewFilter{Limit: 2}
	for {
		p := w.reviews(t, w.d.BusinessID, f)
		for _, v := range p.Items {
			if seen[v.MutationID] {
				t.Fatalf("%s listed twice", v.MutationID)
			}
			seen[v.MutationID] = true
		}
		if p.NextCursor == nil {
			break
		}
		f.After = p.NextCursor
	}
	if len(seen) != 3 {
		t.Fatalf("paged %d items, want 3", len(seen))
	}
}

func TestReviewIsScopedToTheBusinessAndOutlets(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "order.complete", `{"fail":"invalid"}`)
	w.push(t, w.d, m)

	// Another business: nothing, and the id is not found.
	if p := w.reviews(t, w.other.BusinessID, api.ReviewFilter{}); len(p.Items) != 0 || p.OpenCount != 0 {
		t.Fatalf("other business sees %d items, open %d", len(p.Items), p.OpenCount)
	}
	if _, err := w.svc.GetReview(context.Background(), w.other.BusinessID, nil, m.ID); !isCode(err, "not_found") {
		t.Fatalf("other business get = %v, want not found", err)
	}
	if _, _, err := w.svc.ResolveReview(context.Background(), w.other.BusinessID, nil, m.ID, "", w.member(t, w.other.BusinessID), uuid.Nil); !isCode(err, "not_found") {
		t.Fatalf("other business resolve = %v, want not found", err)
	}

	// A member limited to another outlet sees nothing of this one; no outlet at all is nothing too.
	elsewhere := []uuid.UUID{uuid.New()}
	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{Outlets: elsewhere}); len(p.Items) != 0 || p.OpenCount != 0 {
		t.Fatalf("out of scope sees %d items, open %d", len(p.Items), p.OpenCount)
	}
	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{Outlets: []uuid.UUID{}}); len(p.Items) != 0 {
		t.Fatalf("empty scope sees %d items", len(p.Items))
	}
	if _, err := w.svc.GetReview(context.Background(), w.d.BusinessID, elsewhere, m.ID); !isCode(err, "not_found") {
		t.Fatalf("out of scope get = %v, want not found", err)
	}
	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{Outlets: []uuid.UUID{w.outlet}}); len(p.Items) != 1 {
		t.Fatalf("in scope sees %d items, want 1", len(p.Items))
	}
}

func TestResolvingAReviewIsOnceAndAudited(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "order.complete", `{"review":true}`)
	w.push(t, w.d, m)
	by := w.member(t, w.d.BusinessID)
	ctx := context.Background()

	v, changed, err := w.svc.ResolveReview(ctx, w.d.BusinessID, nil, m.ID, "  Sudah dicek, selisih pembulatan  ", by, uuid.Nil)
	if err != nil || !changed {
		t.Fatalf("resolve = %v, changed %v", err, changed)
	}
	if v.Status != api.ReviewResolved || v.Note != "Sudah dicek, selisih pembulatan" || v.ResolvedBy == nil || *v.ResolvedBy != by || v.ResolvedAt == nil || v.ResolverName == "" {
		t.Fatalf("resolved = %+v", v)
	}
	// Again: same answer, no second row, no second audit entry.
	v2, changed, err := w.svc.ResolveReview(ctx, w.d.BusinessID, nil, m.ID, "lain", by, uuid.Nil)
	if err != nil || changed || v2.Note != v.Note {
		t.Fatalf("second resolve = %+v, changed %v, err %v", v2, changed, err)
	}
	if n := w.count(t, `select count(*) from audit_log where action = 'sync.review.resolve' and target_id = $1 and business_id = $2`, m.ID, w.d.BusinessID); n != 1 {
		t.Fatalf("audit entries = %d, want 1", n)
	}
	// The row cannot be changed afterwards, not even by the table owner.
	if _, err := w.db.Owner.Exec(ctx, `update sync_review_resolutions set note = 'x' where mutation_id = $1`, m.ID); err == nil {
		t.Fatal("a resolution was changed")
	}

	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{Status: api.ReviewOpen}); len(p.Items) != 0 || p.OpenCount != 0 {
		t.Fatalf("open after resolve: %d items, count %d", len(p.Items), p.OpenCount)
	}
	if p := w.reviews(t, w.d.BusinessID, api.ReviewFilter{Status: api.ReviewResolved}); len(p.Items) != 1 {
		t.Fatalf("resolved list = %d items", len(p.Items))
	}

	long := make([]rune, api.MaxReviewNote+1)
	for i := range long {
		long[i] = 'a'
	}
	m2 := mut(2, "order.complete", `{"review":true}`)
	w.push(t, w.d, m2)
	if _, _, err := w.svc.ResolveReview(ctx, w.d.BusinessID, nil, m2.ID, string(long), by, uuid.Nil); err == nil {
		t.Fatal("a note over the limit was accepted")
	}
}

func TestHeldMutationIsDecidedNotAcknowledged(t *testing.T) {
	w := newWorld(t)
	m := mut(1, "order.complete", `{"order":{"id":"`+uuid.NewString()+`","total":5000}}`)
	w.push(t, w.revoked(w.d), m)
	ctx := context.Background()

	v, err := w.svc.GetReview(ctx, w.d.BusinessID, nil, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Held || v.Status != api.ReviewOpen || v.Code != api.CodeDeviceRevoked || v.Summary == nil || v.Summary.Total == nil || *v.Summary.Total != 5000 {
		t.Fatalf("held review = %+v", v)
	}
	if _, _, err := w.svc.ResolveReview(ctx, w.d.BusinessID, nil, m.ID, "", w.member(t, w.d.BusinessID), uuid.Nil); !isCode(err, "held_needs_decision") {
		t.Fatalf("acknowledge held = %v, want held_needs_decision", err)
	}

	// The owner refuses it on the devices screen: it is handled.
	w.resolve(t, w.d, false, m.ID)
	v, err = w.svc.GetReview(ctx, w.d.BusinessID, nil, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Held || v.Status != api.ReviewResolved || v.Code != api.CodeRejectedByOwner || v.ResolvedAt == nil {
		t.Fatalf("after reject = %+v", v)
	}
}
