//go:build integration

package main

// PAR-23: the subscription bundle structure. Nothing is seeded; a bundle appears only when the platform admin
// has set its discount, and its quote only when Tumbuh has a price.

import (
	"context"
	"testing"

	"pos/api/internal/core/billing"
	"pos/api/internal/platform/dbtest"
)

func TestBundlesAreEmptyUntilSetAndQuoted(t *testing.T) {
	d := dbtest.New(t)
	ctx := context.Background()
	var n int
	if err := d.Owner.QueryRow(ctx, `select count(*) from billing_bundles`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d bundles seeded (%v): durations and discounts are not decided (Q8)", n, err)
	}
	// pos_app reads but never writes the list.
	if _, err := d.App.Exec(ctx, `select count(*) from billing_bundles`); err != nil {
		t.Fatalf("pos_app cannot read bundles: %v", err)
	}
	if _, err := d.App.Exec(ctx, `insert into billing_bundles (months, discount_bps) values (6, 100)`); err == nil {
		t.Fatal("pos_app set a bundle")
	}

	w := newBillingWorld(t)
	ov, err := w.svc.Overview(ctx, w.biz)
	if err != nil || len(ov.Bundles) != 0 {
		t.Fatalf("overview without bundles: %+v %v", ov.Bundles, err)
	}
	// A bundle without a discount is not offered; with a discount but no Tumbuh price it has no quote.
	w.exec(t, `insert into billing_bundles (months, discount_bps) values (6, null), (12, 1000)`)
	if ov, err = w.svc.Overview(ctx, w.biz); err != nil || len(ov.Bundles) != 1 || ov.Bundles[0].Months != 12 || ov.Bundles[0].DiscountBP != 1000 || ov.Bundles[0].Quote != nil {
		t.Fatalf("bundle without a price: %+v %v", ov.Bundles, err)
	}
	// With a (test) price the quote is the price times outlets times months, less the discount.
	w.setPrices(t)
	if ov, err = w.svc.Overview(ctx, w.biz); err != nil || len(ov.Bundles) != 1 || ov.Bundles[0].Quote == nil {
		t.Fatalf("bundle with a price: %+v %v", ov.Bundles, err)
	}
	q := ov.Bundles[0].Quote
	want := billing.QuoteBundle(billingTestPlanPrice, ov.Usage.Outlets, 12, 1000)
	if *q != want || q.List-q.Discount != q.Total {
		t.Fatalf("quote %+v, want %+v", *q, want)
	}
}
