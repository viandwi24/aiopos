//go:build integration

package main

// The sales summary (GET /v1/reports/sales-summary, issue #150) over real Postgres. The sales are
// pushed the way a tablet pushes them, through core/sync, so the figures are what the server really
// stored. It lives in cmd/api next to the other end-to-end sales tests.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	"pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// lineSpec is one line of a test sale: price and discount in rupiah, qty 1.
type lineSpec struct{ price, discount int64 }

// summarySale is a takeaway sale of the shop (no service charge) with exactly these lines and totals,
// closed at a given time. The test states the totals by hand, as the contract's vectors do, so the
// server's recomputation must agree (the sale must not be flagged total_mismatch).
func summarySale(sh tenantShop, at time.Time, inclusive bool, subtotal, discount, tax, total int64, orderDiscount int64, lines ...lineSpec) *sale {
	s := sh.sale().closedAt(at)
	s.order["tax_inclusive"] = inclusive
	s.order["subtotal"], s.order["discount_total"], s.order["tax_total"] = subtotal, discount, tax
	s.order["total"], s.order["paid_total"] = total, total
	s.lines = nil
	for i, l := range lines {
		net := l.price - l.discount
		alloc := int64(0)
		if i == 0 {
			alloc = orderDiscount
		}
		s.lines = append(s.lines, map[string]any{
			"id": uuid.New(), "order_id": s.id(), "product_id": uuid.New(), "variant_id": sh.coffee, "product_name": "Kopi", "variant_name": "",
			"qty": 1, "unit_price": l.price, "tax_exempt": false, "note": "", "status": "active", "created_at": s.order["created_at"],
			"gross": l.price, "line_discount": l.discount, "order_discount_alloc": alloc, "net": net - alloc,
		})
	}
	s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = total, total, 0
	return s
}

// pushOK pushes a sale and insists it was stored clean: a flagged sale would still count, but then
// the test would be checking figures the tablet did not agree with.
func (w *salesWorld) pushOK(t *testing.T, sh tenantShop, s *sale) {
	t.Helper()
	if s.order["discount_total"] != int64(0) { // a discount is stored and counted, and flagged for a look (CORE-12)
		want(t, w.push(t, sh, sh.cashier, s), syncapi.NeedsReview, "discount_unverified")
	} else {
		want(t, w.push(t, sh, sh.cashier, s), syncapi.Applied, "")
	}
	if n := w.count(t, sh.biz, `select count(*) from orders where id = $1 and total_mismatch`, s.id()); n != 0 {
		t.Fatalf("the server computed other totals than the test states for %s", s.id())
	}
}

func (w *salesWorld) summary(t *testing.T, biz uuid.UUID, from, to string, outlets []uuid.UUID) api.SalesSummary {
	t.Helper()
	s, err := reports.New(tenant.New(w.d.App), platform.Business{}).SalesSummary(context.Background(), biz, api.SalesQuery{From: from, To: to, Outlets: outlets})
	if err != nil {
		t.Fatalf("SalesSummary(%s..%s): %v", from, to, err)
	}
	return s
}

func figures(s api.SalesSummary) [9]int64 {
	return [9]int64{s.OrderCount, s.PaymentCount, s.GrossSales, s.Discounts, s.Refunds, s.NetSales, s.Tax, s.ServiceCharge, s.TotalSales}
}

func TestSalesSummaryFigures(t *testing.T) {
	w := newSalesWorld(t)
	day := at(3, 0, 3) // 10:00 in Jakarta, 3 Dec 2026

	// Rp18.000 + Rp20.000, tax 11% on top: subtotal 38.000, tax 4.180, total 42.180.
	a := summarySale(w.a, day, false, 38000, 0, 4180, 42180, 0, lineSpec{18000, 0}, lineSpec{20000, 0})
	w.pushOK(t, w.a, a)
	got := w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", nil)
	// order, payment, gross, discounts, refunds, net, tax, service, total
	if f := figures(got); f != [9]int64{1, 1, 38000, 0, 0, 38000, 4180, 0, 42180} {
		t.Fatalf("one sale: %v", f)
	}
	if got.AverageOrder != 38000 || got.Timezone != "Asia/Jakarta" || got.From != "2026-12-03" || got.To != "2026-12-03" {
		t.Fatalf("header: %+v", got)
	}

	t.Run("a resent sale changes no figure", func(t *testing.T) {
		m := uuid.New()
		want(t, w.pushRaw(t, w.a, w.a.cashier, m, a.raw()), syncapi.Applied, "")
		want(t, w.pushRaw(t, w.a, w.a.cashier, m, a.raw()), syncapi.Duplicate, "") // the same mutation again
		want(t, w.push(t, w.a, w.a.cashier, a), syncapi.Applied, "")               // the same sale in a new mutation
		if f := figures(w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", nil)); f != [9]int64{1, 1, 38000, 0, 0, 38000, 4180, 0, 42180} {
			t.Fatalf("after resends: %v", f)
		}
	})

	t.Run("discounts and the tax inside a price", func(t *testing.T) {
		// Price includes tax (V3 of the money vectors): 22.200 holds 2.200 of tax, so 20.000 is net.
		w.pushOK(t, w.a, summarySale(w.a, day, true, 22200, 0, 2200, 22200, 0, lineSpec{22200, 0}))
		// A line discount of 5.000 and an order discount of 2.000 on 30.000: subtotal 25.000, base 23.000,
		// tax 11% of 23.000 = 2.530, total 25.530. Gross is the price before both discounts.
		w.pushOK(t, w.a, summarySale(w.a, day, false, 25000, 7000, 2530, 25530, 2000, lineSpec{30000, 5000}))
		got := w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", nil)
		// gross 38.000+22.200+30.000, discounts 7.000, tax 4.180+2.200+2.530,
		// net = gross - discounts - the 2.200 inside the price = 81.000, total 42.180+22.200+25.530
		if f := figures(got); f != [9]int64{3, 3, 90200, 7000, 0, 81000, 8910, 0, 89910} {
			t.Fatalf("three sales: %v", f)
		}
		if got.AverageOrder != 27000 {
			t.Fatalf("average %d, want 81000/3", got.AverageOrder)
		}
		// The per-product report splits the 2.200 inside the price over the lines and lands on the same net.
		p, err := reports.New(tenant.New(w.d.App), platform.Business{}).SalesByProduct(context.Background(), w.a.biz,
			api.SalesQuery{From: "2026-12-03", To: "2026-12-03"})
		if err != nil {
			t.Fatal(err)
		}
		if p.Totals.GrossSales != got.GrossSales || p.Totals.Discounts != got.Discounts || p.Totals.TaxInsidePrice != 2200 ||
			p.Totals.NetSales != got.NetSales {
			t.Fatalf("per product totals %+v, summary %+v", p.Totals, got)
		}
	})

	t.Run("another business sees none of it", func(t *testing.T) {
		if f := figures(w.summary(t, w.b.biz, "2026-12-03", "2026-12-03", nil)); f != [9]int64{} {
			t.Fatalf("business b saw %v", f)
		}
		w.pushOK(t, w.b, summarySale(w.b, day, false, 10000, 0, 1100, 11100, 0, lineSpec{10000, 0}))
		if f := figures(w.summary(t, w.b.biz, "2026-12-03", "2026-12-03", nil)); f != [9]int64{1, 1, 10000, 0, 0, 10000, 1100, 0, 11100} {
			t.Fatalf("business b: %v", f)
		}
		if f := figures(w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", nil)); f[0] != 3 {
			t.Fatalf("business a changed: %v", f)
		}
	})

	t.Run("outlets: all, one, a list, none", func(t *testing.T) {
		// Move one sale to the other outlet of the shop; the tablet is paired to the first.
		w.exec(t, w.a.biz, `update orders set outlet_id = $1 where id = $2`, w.a.otherOutlet, a.id())
		w.exec(t, w.a.biz, `update payments set outlet_id = $1 where order_id = $2`, w.a.otherOutlet, a.id())
		both := []uuid.UUID{w.a.outlet, w.a.otherOutlet}
		for _, c := range []struct {
			name    string
			outlets []uuid.UUID
			orders  int64
			gross   int64
		}{
			{"all", nil, 3, 90200},
			{"the main outlet", []uuid.UUID{w.a.outlet}, 2, 52200},
			{"the other outlet", []uuid.UUID{w.a.otherOutlet}, 1, 38000},
			{"a list", both, 3, 90200},
			{"an empty list is none", []uuid.UUID{}, 0, 0},
			{"a stranger's outlet", []uuid.UUID{w.b.outlet}, 0, 0},
		} {
			got := w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", c.outlets)
			if got.OrderCount != c.orders || got.GrossSales != c.gross {
				t.Errorf("%s: %d orders, gross %d; want %d, %d", c.name, got.OrderCount, got.GrossSales, c.orders, c.gross)
			}
		}
	})

	t.Run("only completed sales count", func(t *testing.T) {
		before := w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", nil)
		v := summarySale(w.a, day, false, 10000, 0, 1100, 11100, 0, lineSpec{10000, 0})
		w.pushOK(t, w.a, v)
		if n := w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", nil).OrderCount; n != before.OrderCount+1 {
			t.Fatalf("a new sale was not counted: %d", n)
		}
		w.exec(t, w.a.biz, `update orders set status = 'voided', voided_by = created_by, void_reason = 'salah input' where id = $1`, v.id())
		if got := w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", nil); figures(got) != figures(before) {
			t.Fatalf("a voided sale still counts: %v, before %v", figures(got), figures(before))
		}
		// A refund comes off the net sales on the day of the refund (CORE-24): Rp5.000 of goods. The
		// figure is the sum of its refund_lines (amount, without the tax inside the price), the same rows
		// the per-product report reads, so the two reports always agree.
		refund := uuid.New()
		w.exec(t, w.a.biz, `insert into refunds (id, business_id, outlet_id, device_id, order_id, reason_code, total, lines_amount, tax,
			created_by, approved_by, created_at) values ($1, $2, $3, $4, $5, 'returned', 5550, 5000, 550, $6, $6, $7)`,
			refund, w.a.biz, w.a.outlet, w.a.device, a.id(), w.a.cashier, day)
		w.exec(t, w.a.biz, `insert into refund_lines (id, business_id, refund_id, order_line_id, qty, amount, tax_amount)
			values ($1, $2, $3, $4, 1, 5000, 550)`, uuid.New(), w.a.biz, refund, a.lines[0]["id"])
		if got := w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", nil); got.Refunds != 5000 || got.NetSales != before.NetSales-5000 {
			t.Fatalf("refund: %d refunds, net %d (was %d)", got.Refunds, got.NetSales, before.NetSales)
		}
	})
}

func TestSalesSummaryDaysFollowTheBusinessZone(t *testing.T) {
	w := newSalesWorld(t)
	// 16:59:59Z is the last second of 2 Dec in Jakarta (UTC+7); 17:00:00Z is the first of 3 Dec.
	w.pushOK(t, w.a, summarySale(w.a, time.Date(2026, 12, 2, 16, 59, 59, 0, time.UTC), false, 10000, 0, 1100, 11100, 0, lineSpec{10000, 0}))
	w.pushOK(t, w.a, summarySale(w.a, time.Date(2026, 12, 2, 17, 0, 0, 0, time.UTC), false, 20000, 0, 2200, 22200, 0, lineSpec{20000, 0}))

	for _, c := range []struct {
		from, to string
		orders   int64
		gross    int64
	}{
		{"2026-12-02", "2026-12-02", 1, 10000},
		{"2026-12-03", "2026-12-03", 1, 20000},
		{"2026-12-02", "2026-12-03", 2, 30000},
		{"2026-12-01", "2026-12-04", 2, 30000},
		{"2026-12-04", "2026-12-04", 0, 0},
	} {
		got := w.summary(t, w.a.biz, c.from, c.to, nil)
		if got.OrderCount != c.orders || got.GrossSales != c.gross {
			t.Errorf("%s..%s: %d orders, gross %d; want %d, %d", c.from, c.to, got.OrderCount, got.GrossSales, c.orders, c.gross)
		}
	}

	// Jayapura is UTC+9: the same two sales are 01:59:59 and 02:00:00 on the 3rd, both on one day.
	w.exec(t, w.a.biz, `update businesses set timezone = 'Asia/Jayapura' where id = $1`, w.a.biz)
	got := w.summary(t, w.a.biz, "2026-12-03", "2026-12-03", nil)
	if got.Timezone != "Asia/Jayapura" || got.OrderCount != 2 {
		t.Fatalf("Jayapura: %s, %d orders on the 3rd; want both", got.Timezone, got.OrderCount)
	}
	if n := w.summary(t, w.a.biz, "2026-12-02", "2026-12-02", nil).OrderCount; n != 0 {
		t.Fatalf("Jayapura: %d orders on the 2nd, want 0", n)
	}
}

func TestSalesSummaryRefusesBadRanges(t *testing.T) {
	w := newSalesWorld(t)
	svc := reports.New(tenant.New(w.d.App), platform.Business{})
	for _, c := range []struct{ name, from, to string }{
		{"not a date", "kemarin", "2026-12-03"},
		{"to is not a date", "2026-12-03", "besok"},
		{"empty", "", ""},
		{"from after to", "2026-12-04", "2026-12-03"},
		{"too long", "2026-01-01", "2027-01-02"}, // 367 days
	} {
		_, err := svc.SalesSummary(context.Background(), w.a.biz, api.SalesQuery{From: c.from, To: c.to})
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Kind() != apperr.KindBadRequest {
			t.Errorf("%s: %v, want a 400 problem", c.name, err)
		}
	}
	// 366 days is the longest that passes: a leap year in full, and a single day.
	for _, c := range []struct{ from, to string }{{"2028-01-01", "2028-12-31"}, {"2026-12-03", "2026-12-03"}} {
		if _, err := svc.SalesSummary(context.Background(), w.a.biz, api.SalesQuery{From: c.from, To: c.to}); err != nil {
			t.Errorf("%s..%s: %v", c.from, c.to, err)
		}
	}
}
