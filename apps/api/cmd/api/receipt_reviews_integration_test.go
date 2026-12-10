//go:build integration

package main

// Receipt reviews (PAR-10): a buyer rates the shop from a digital receipt; one review per order; the owner may
// only hide. Over real Postgres as pos_app.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/receipts"
	receiptsapi "pos/api/internal/core/receipts/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

type reviewWorld struct {
	*salesWorld
	svc   *receipts.Service
	token string
	order uuid.UUID
}

func newReviewWorld(t *testing.T) *reviewWorld {
	t.Helper()
	w := newBareSalesWorld(t)
	s := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	token := newReceiptToken()
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(s.id(), token)), syncapi.Applied, "")
	return &reviewWorld{salesWorld: w, svc: receipts.New(tenant.New(w.d.App), 0, nil), token: token, order: s.id()}
}

func (w *reviewWorld) enable(t *testing.T, on bool) {
	t.Helper()
	w.exec(t, w.a.biz, `update business_settings set receipt_reviews_enabled = $2 where business_id = $1`, w.a.biz, on)
}

func TestReceiptReviewOffByDefaultAndPageUnchanged(t *testing.T) {
	w := newReviewWorld(t)
	ctx := context.Background()
	rc, err := w.svc.Public(ctx, w.token)
	if err != nil || rc.Review != nil {
		t.Fatalf("feature off must leave the receipt exactly as before: %+v %v", rc.Review, err)
	}
	if err := w.svc.SubmitReview(ctx, w.token, receiptsapi.ReviewInput{Rating: 5}); !errors.Is(err, receiptsapi.ErrReviewsOff) {
		t.Fatalf("review while off: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from receipt_reviews`); n != 0 {
		t.Fatalf("%d reviews stored while off", n)
	}
}

func TestReceiptReviewSubmitOnceAndList(t *testing.T) {
	w := newReviewWorld(t)
	ctx := context.Background()
	w.enable(t, true)

	rc, err := w.svc.Public(ctx, w.token)
	if err != nil || rc.Review == nil || rc.Review.Submitted {
		t.Fatalf("on, not yet reviewed: %+v %v", rc.Review, err)
	}
	long := strings.Repeat("a", receiptsapi.MaxCommentLen+1)
	for name, in := range map[string]receiptsapi.ReviewInput{
		"zero stars":   {Rating: 0},
		"six stars":    {Rating: 6},
		"long comment": {Rating: 4, Comment: long},
		"long nick":    {Rating: 4, Nickname: strings.Repeat("n", receiptsapi.MaxNicknameLen+1)},
	} {
		if err := w.svc.SubmitReview(ctx, w.token, in); !hasCode(err, "review_invalid") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Exactly the limit is fine; control characters are dropped.
	exact := strings.Repeat("é", receiptsapi.MaxCommentLen)
	if err := w.svc.SubmitReview(ctx, w.token, receiptsapi.ReviewInput{Rating: 4, Comment: exact, Nickname: "  Bu\x00di ​ "}); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if err := w.svc.SubmitReview(ctx, w.token, receiptsapi.ReviewInput{Rating: 1}); !errors.Is(err, receiptsapi.ErrAlreadyReviewed) {
		t.Fatalf("second review: %v", err)
	}
	// Another token of the same order does not allow a second review either.
	other := newReceiptToken()
	want(t, w.pushLink(t, w.a, w.a.cashier, uuid.New(), linkBody(w.order, other)), syncapi.Applied, "")
	if err := w.svc.SubmitReview(ctx, other, receiptsapi.ReviewInput{Rating: 1}); !errors.Is(err, receiptsapi.ErrAlreadyReviewed) {
		t.Fatalf("second token: %v", err)
	}
	rc, _ = w.svc.Public(ctx, w.token)
	if rc.Review == nil || !rc.Review.Submitted {
		t.Fatalf("receipt should say reviewed: %+v", rc.Review)
	}

	l, err := w.svc.ListReviews(ctx, w.a.biz, receiptsapi.ReviewFilter{})
	if err != nil || !l.Enabled || l.Total != 1 || l.Summary.Total != 1 || l.Summary.Average != 4 || l.Summary.Distribution[3] != 1 || l.Summary.Recent != 1 {
		t.Fatalf("list %+v %v", l, err)
	}
	it := l.Items[0]
	if it.Nickname != "Budi" || it.Rating != 4 || it.OrderID != w.order || len([]rune(it.Comment)) != receiptsapi.MaxCommentLen {
		t.Fatalf("item %+v", it)
	}
	if f, err := w.svc.ListReviews(ctx, w.a.biz, receiptsapi.ReviewFilter{Rating: 5}); err != nil || f.Total != 0 || len(f.Items) != 0 {
		t.Fatalf("star filter: %+v %v", f, err)
	}
	// Business B sees nothing of A.
	if lb, err := w.svc.ListReviews(ctx, w.b.biz, receiptsapi.ReviewFilter{IncludeHidden: true}); err != nil || lb.Total != 0 || lb.Summary.Total != 0 {
		t.Fatalf("business B: %+v %v", lb, err)
	}
}

func TestReceiptReviewTokenAndExpiry(t *testing.T) {
	w := newReviewWorld(t)
	ctx := context.Background()
	w.enable(t, true)
	if err := w.svc.SubmitReview(ctx, newReceiptToken(), receiptsapi.ReviewInput{Rating: 5}); !errors.Is(err, receiptsapi.ErrNotFound) {
		t.Fatalf("unknown token: %v", err)
	}
	if err := w.svc.SubmitReview(ctx, "short", receiptsapi.ReviewInput{Rating: 5}); !errors.Is(err, receiptsapi.ErrNotFound) {
		t.Fatalf("malformed token: %v", err)
	}
	var closed time.Time
	if err := w.d.Owner.QueryRow(ctx, `select closed_at from orders where id = $1`, w.order).Scan(&closed); err != nil {
		t.Fatal(err)
	}
	late := receipts.New(tenant.New(w.d.App), 12, func() time.Time { return closed.UTC().AddDate(0, 12, 1) })
	if err := late.SubmitReview(ctx, w.token, receiptsapi.ReviewInput{Rating: 5}); !errors.Is(err, receiptsapi.ErrExpired) {
		t.Fatalf("expired link: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from receipt_reviews`); n != 0 {
		t.Fatalf("%d reviews stored by refused attempts", n)
	}
}

func TestReceiptReviewHideNeverDeletes(t *testing.T) {
	w := newReviewWorld(t)
	ctx := context.Background()
	w.enable(t, true)
	if err := w.svc.SubmitReview(ctx, w.token, receiptsapi.ReviewInput{Rating: 2, Comment: "kurang ramah"}); err != nil {
		t.Fatal(err)
	}
	l, _ := w.svc.ListReviews(ctx, w.a.biz, receiptsapi.ReviewFilter{})
	id := l.Items[0].ID
	by := auth.Principal{Kind: auth.KindUser, MembershipID: w.a.cashier, BusinessID: w.a.biz}

	if err := w.svc.HideReview(ctx, w.a.biz, id, by, "x"); !hasCode(err, "review_invalid") {
		t.Fatalf("short reason: %v", err)
	}
	if err := w.svc.HideReview(ctx, w.b.biz, id, by, "spam"); !errors.Is(err, receiptsapi.ErrReviewNotFound) {
		t.Fatalf("other business: %v", err)
	}
	if err := w.svc.HideReview(ctx, w.a.biz, id, by, "ulasan palsu"); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.HideReview(ctx, w.a.biz, id, by, "ulasan palsu"); !errors.Is(err, receiptsapi.ErrReviewHidden) {
		t.Fatalf("hide twice: %v", err)
	}
	l, _ = w.svc.ListReviews(ctx, w.a.biz, receiptsapi.ReviewFilter{})
	if l.Summary.Total != 0 || len(l.Items) != 0 {
		t.Fatalf("hidden review still in the summary: %+v", l)
	}
	l, _ = w.svc.ListReviews(ctx, w.a.biz, receiptsapi.ReviewFilter{IncludeHidden: true})
	if len(l.Items) != 1 || l.Items[0].HiddenAt == nil || *l.Items[0].HiddenReason != "ulasan palsu" {
		t.Fatalf("hidden list %+v", l.Items)
	}
	// Still one review per order after hiding it.
	if err := w.svc.SubmitReview(ctx, w.token, receiptsapi.ReviewInput{Rating: 5}); !errors.Is(err, receiptsapi.ErrAlreadyReviewed) {
		t.Fatalf("after hide: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where action = $1`, receipts.AuditReviewHidden); n != 1 {
		t.Fatalf("%d audit rows", n)
	}

	// The table itself refuses delete and edit, even to the table owner's trigger path.
	r := tenant.New(w.d.App)
	for name, q := range map[string]string{
		"delete":       `delete from receipt_reviews`,
		"edit rating":  `update receipt_reviews set rating = 5`,
		"edit comment": `update receipt_reviews set comment = 'x'`,
		"unhide":       `update receipt_reviews set hidden_at = null, hidden_reason = null`,
	} {
		err := r.Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, q)
			return err
		})
		if err == nil {
			t.Errorf("%s: the database allowed it", name)
		}
	}
}

func TestReceiptReviewSettingAndIsolation(t *testing.T) {
	w := newReviewWorld(t)
	ctx := context.Background()
	by := auth.Principal{Kind: auth.KindUser, MembershipID: w.a.cashier, BusinessID: w.a.biz}
	if err := w.svc.SetReviewsEnabled(ctx, w.a.biz, by, true); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.SetReviewsEnabled(ctx, w.a.biz, by, true); err != nil { // no change, no second audit row
		t.Fatal(err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where action = $1`, receipts.AuditReviewsToggle); n != 1 {
		t.Fatalf("%d setting audit rows", n)
	}
	// Business B stays off.
	if on := w.count(t, w.b.biz, `select count(*) from business_settings where business_id = $1 and receipt_reviews_enabled`, w.b.biz); on != 0 {
		t.Fatal("business B switched on by A")
	}

	if err := w.svc.SubmitReview(ctx, w.token, receiptsapi.ReviewInput{Rating: 3}); err != nil {
		t.Fatal(err)
	}
	// RLS as pos_app: B reads no review of A, and cannot insert one for A's order.
	r := tenant.New(w.d.App)
	var n int
	if err := r.ReadTx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from receipt_reviews`).Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("business B sees %d reviews (%v)", n, err)
	}
	err := r.Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into receipt_reviews (id, business_id, order_id, rating) values ($1, $2, $3, 5)`, uuid.New(), w.a.biz, w.order)
		return err
	})
	if err == nil {
		t.Fatal("business B inserted a review into A")
	}
}
