//go:build integration

package main

// ADR-0008: the daily check finds a stock_balances row that no longer equals the sum of its
// movements, writes one audit entry in that business only, and changes no stock.

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/platform/tenant"
)

func TestDailyStockBalanceCheckFlagsADriftedBalance(t *testing.T) {
	w := newStockWorld(t)
	ctx := context.Background()
	in := stockapi.Adjustment{ID: uuid.New(), OutletID: w.a.outlet, VariantID: w.a.coffee, QtyDelta: "5", Reason: stockapi.AdjustReceived}
	if _, err := w.svc.Adjust(ctx, w.a.biz, in, ownerActor(w.owner)); err != nil {
		t.Fatal(err)
	}
	checker := stock.NewBalanceChecker(tenant.New(w.d.App), nil)

	res, err := checker.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Businesses < 2 || len(res.Mismatches) != 0 {
		t.Fatalf("clean ledger: %+v", res)
	}

	// A balance changed outside the ledger (as the owner, past the app's rules).
	tx, err := w.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", w.a.biz.String()); err != nil {
		t.Fatal(err)
	}
	if tag, err := tx.Exec(ctx, `update stock_balances set on_hand = 7 where business_id = $1 and variant_id = $2`, w.a.biz, w.a.coffee); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("drift: %v %v", tag, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	res, err = checker.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := res.Mismatches[w.a.biz]
	if len(got) != 1 || got[0].OnHand != "7" || got[0].MovementsTotal != "5" || got[0].VariantID != w.a.coffee {
		t.Fatalf("mismatches %+v", res.Mismatches)
	}
	if len(res.Mismatches[w.b.biz]) != 0 {
		t.Fatal("business B has no drift")
	}
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where business_id = $1 and action = $2`, w.a.biz, stock.AuditBalanceMismatch); n != 1 {
		t.Fatalf("%d audit entries in A, want 1", n)
	}
	if n := w.count(t, w.b.biz, `select count(*) from audit_log where business_id = $1 and action = $2`, w.b.biz, stock.AuditBalanceMismatch); n != 0 {
		t.Fatalf("%d audit entries in B, want 0", n)
	}
	// The check never repairs.
	if got := w.onHand(t, w.a.coffee); got != "7" {
		t.Fatalf("on hand %s after the check, want 7 untouched", got)
	}
	// The scan setting shows business rows only inside ScanBusinessesTx: a plain global tx sees none.
	var seen int
	if err := tenant.New(w.d.App).GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from businesses`).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Fatalf("global tx sees %d businesses (%v)", seen, err)
	}
}
