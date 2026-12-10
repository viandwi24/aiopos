//go:build integration

package main

// The five standard reports (CORE-31), their export (US-132) and the owner summary (CORE-32) over
// real Postgres, with sales, a refund and a void pushed the way a tablet pushes them. The acceptance
// criterion: the five reports agree with each other for the same range and fixed sample data.

import (
	"bytes"
	"context"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	"pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/tenant"
)

func TestStandardReportsReconcile(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	// Two sales of 2 x coffee (Rp15.000, cost Rp6.000) + 1 x tea (Rp20.000, no cost), 11% tax on top:
	// 55.500 each, paid Rp20.000 cash and Rp35.500 card.
	first := c.mixedSale(t, shift, time.Now().Add(-30*time.Minute))
	c.mixedSale(t, shift, time.Now().Add(-20*time.Minute))
	// One coffee of the first sale back in cash: 15.000 + 1.650 tax.
	coffee := first.lines[0]["id"].(uuid.UUID)
	want(t, c.send(t, "refund.create", c.cashier, c.supervisor,
		refundBody(first.id(), shift, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	// An open bill voided whole by the supervisor: 30.000 + 20.000 of lines.
	bill, _, _ := c.openBill(t, shift)
	want(t, c.send(t, "order.void", c.supervisor, uuid.Nil, map[string]any{"order_id": bill, "reason_code": "customer_cancelled"}), syncapi.Applied, "")

	svc := reports.New(tenant.New(c.d.App), platform.Business{})
	ctx := context.Background()
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	today := time.Now().In(jkt)
	q := api.SalesQuery{From: today.AddDate(0, 0, -1).Format("2006-01-02"), To: today.Format("2006-01-02"), ShowProfit: true, ShowExpected: true}

	sum, err := svc.SalesSummary(ctx, c.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	prod, err := svc.SalesByProduct(ctx, c.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	pay, err := svc.PaymentMethods(ctx, c.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := svc.ShiftsCashiers(ctx, c.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := svc.Receivables(ctx, c.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}

	// The sample's figures, stated by hand.
	if sum.OrderCount != 2 || sum.GrossSales != 100000 || sum.Discounts != 0 || sum.Refunds != 15000 || sum.NetSales != 85000 ||
		sum.Tax != 11000 || sum.TotalSales != 111000 {
		t.Fatalf("summary: %+v", sum)
	}
	// Profit: coffee 4 x (15.000 - 6.000) = 36.000, minus the refunded one 9.000; tea has no cost.
	if sum.GrossProfit == nil || *sum.GrossProfit != 27000 || sum.LinesWithoutCost != 2 {
		t.Fatalf("summary profit %v, lines without cost %d", sum.GrossProfit, sum.LinesWithoutCost)
	}

	// Summary = per product.
	tot := prod.Totals
	if tot.GrossSales != sum.GrossSales || tot.Discounts != sum.Discounts || tot.Refunds != sum.Refunds ||
		tot.NetSales != sum.NetSales || tot.GrossProfit == nil || *tot.GrossProfit != *sum.GrossProfit || tot.LinesWithoutCost != sum.LinesWithoutCost {
		t.Fatalf("per product totals %+v disagree with summary %+v", tot, sum)
	}
	if tot.Qty != "6" || tot.RefundedQty != "1" || len(prod.Variants) != 2 || len(prod.Categories) != 1 {
		t.Fatalf("per product: qty %s refunded %s, %d variants, %d categories", tot.Qty, tot.RefundedQty, len(prod.Variants), len(prod.Categories))
	}
	for _, v := range prod.Variants {
		if v.VariantID == c.a.tea && v.GrossProfit != nil {
			t.Fatalf("tea has no cost, yet profit %d", *v.GrossProfit)
		}
	}

	// Summary = per payment method: what was paid is what was billed; what went back is the refund.
	if pay.Totals.Amount != sum.TotalSales || int64(pay.Totals.PaymentCount) != sum.PaymentCount || pay.Totals.Refunded != 16650 ||
		pay.Totals.Net != sum.TotalSales-16650 {
		t.Fatalf("payment totals %+v, summary total %d", pay.Totals, sum.TotalSales)
	}
	byMethod := map[string]api.MethodRow{}
	for _, m := range pay.Methods {
		byMethod[m.MethodCode] = m
	}
	if byMethod["cash"].Amount != 40000 || byMethod["cash"].Refunded != 16650 || byMethod["card"].Amount != 71000 || byMethod["card"].Name == "" {
		t.Fatalf("methods %+v", pay.Methods)
	}

	// Summary = per cashier; per cashier refunds = money back per method; the shift holds both sales.
	if sc.Totals.OrderCount != sum.OrderCount || sc.Totals.TotalSales != sum.TotalSales || sc.Totals.RefundAmount != pay.Totals.Refunded ||
		sc.Totals.RefundCount != 1 || sc.Totals.VoidCount != 1 || sc.Totals.VoidAmount != 50000 {
		t.Fatalf("cashier totals %+v", sc.Totals)
	}
	var found bool
	for _, s := range sc.Shifts {
		if s.ShiftID == shift {
			found = true
			if s.OrderCount != 2 || s.SalesTotal != sum.TotalSales || s.Status != "open" || s.OpeningCash != 100000 {
				t.Fatalf("shift row %+v", s)
			}
		}
	}
	if !found {
		t.Fatal("the shift of the sales is not in the report")
	}

	// Receivables (kasbon) are not sold yet: an empty report, and no receivable method was paid.
	if len(rec.Customers) != 0 || rec.Totals.Total != 0 || rec.AsOf != today.Format("2006-01-02") {
		t.Fatalf("receivables %+v", rec)
	}

	t.Run("hidden figures", func(t *testing.T) {
		hq := q
		hq.ShowProfit, hq.ShowExpected = false, false
		s, _ := svc.SalesSummary(ctx, c.a.biz, hq)
		p, _ := svc.SalesByProduct(ctx, c.a.biz, hq)
		if s.GrossProfit != nil || p.Totals.GrossProfit != nil {
			t.Fatal("gross profit shown without report.view_profit")
		}
	})

	t.Run("another business and an outlet outside see nothing", func(t *testing.T) {
		for _, oq := range []api.SalesQuery{{From: q.From, To: q.To}, {From: q.From, To: q.To, Outlets: []uuid.UUID{c.a.otherOutlet}}} {
			biz := c.a.biz
			if oq.Outlets == nil {
				biz = c.b.biz
			}
			p, _ := svc.SalesByProduct(ctx, biz, oq)
			m, _ := svc.PaymentMethods(ctx, biz, oq)
			x, _ := svc.ShiftsCashiers(ctx, biz, oq)
			if len(p.Variants) != 0 || len(m.Methods) != 0 || len(x.Cashiers) != 0 {
				t.Fatalf("leak: %d variants, %d methods, %d cashiers", len(p.Variants), len(m.Methods), len(x.Cashiers))
			}
			for _, s := range x.Shifts { // business b has a shift of its own; ours never shows
				if s.ShiftID == shift || s.OutletID == c.a.outlet {
					t.Fatalf("leak: shift %s", s.ShiftID)
				}
			}
		}
	})

	t.Run("export", func(t *testing.T) {
		for _, name := range []string{api.ReportSalesSummary, api.ReportSalesByProduct, api.ReportPaymentMethods, api.ReportShiftsCashiers, api.ReportReceivables} {
			x, err := svc.Export(ctx, c.a.biz, name, "xlsx", q)
			if err != nil {
				t.Fatalf("%s xlsx: %v", name, err)
			}
			f, err := excelize.OpenReader(bytes.NewReader(x.Data))
			if err != nil || len(f.GetSheetList()) == 0 || !strings.HasSuffix(x.FileName, ".xlsx") {
				t.Fatalf("%s xlsx: %v %v", name, err, x.FileName)
			}
			cs, err := svc.Export(ctx, c.a.biz, name, "csv", q)
			if err != nil || len(cs.Data) == 0 || !strings.HasPrefix(cs.ContentType, "text/csv") {
				t.Fatalf("%s csv: %v", name, err)
			}
		}
		// The per-product CSV's total row holds the summary's gross sales.
		cs, _ := svc.Export(ctx, c.a.biz, api.ReportSalesByProduct, "csv", q)
		r := csv.NewReader(bytes.NewReader(cs.Data))
		r.FieldsPerRecord = -1
		recs, err := r.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		var total []string
		for _, rec := range recs {
			if len(rec) > 6 && rec[0] == "Total" {
				total = rec
				break
			}
		}
		if total == nil || total[6] != "100000" || total[10] != "85000" {
			t.Fatalf("csv total row %v", total)
		}
		// The xlsx keeps money as numbers.
		x, _ := svc.Export(ctx, c.a.biz, api.ReportSalesByProduct, "xlsx", q)
		f, _ := excelize.OpenReader(bytes.NewReader(x.Data))
		v, _ := f.GetCellValue("Per varian", "G2", excelize.Options{RawCellValue: true})
		if v == "" || strings.ContainsAny(v, ".,") {
			t.Fatalf("xlsx gross cell %q", v)
		}
		if _, err := svc.Export(ctx, c.a.biz, "laba-rugi", "csv", q); err == nil {
			t.Fatal("an unknown report was exported")
		}
		if _, err := svc.Export(ctx, c.a.biz, api.ReportSalesSummary, "pdf", q); err == nil {
			t.Fatal("an unknown format was exported")
		}
	})

	t.Run("owner summary", func(t *testing.T) {
		day := today.Format("2006-01-02")
		o, err := svc.OwnerSummary(ctx, c.a.biz, api.OwnerQuery{Date: day, ShowProfit: true, ShowExpected: true})
		if err != nil {
			t.Fatal(err)
		}
		s, _ := svc.SalesSummary(ctx, c.a.biz, api.SalesQuery{From: day, To: day, ShowProfit: true})
		if o.Today.NetSales != s.NetSales || o.Today.OrderCount != s.OrderCount || o.Today.AverageOrder != s.AverageOrder ||
			(s.GrossProfit != nil) != (o.Today.GrossProfit != nil) {
			t.Fatalf("owner today %+v, summary %+v", o.Today, s)
		}
		if o.LastWeek.Date != today.AddDate(0, 0, -7).Format("2006-01-02") || o.LastWeek.OrderCount != 0 {
			t.Fatalf("last week %+v", o.LastWeek)
		}
		if len(o.Devices) != 1 || o.Devices[0].Code != "KMG-K1" {
			t.Fatalf("devices %+v", o.Devices)
		}
		if len(o.TopProducts) == 0 && s.OrderCount > 0 {
			t.Fatal("no top products")
		}
		// Low stock: coffee at 2 with a minimum of 5.
		c.exec(t, c.a.biz, `update product_variants set min_stock = 5 where id = $1`, c.a.coffee)
		c.exec(t, c.a.biz, `insert into stock_balances (business_id, outlet_id, variant_id, on_hand) values ($1, $2, $3, 2)`, c.a.biz, c.a.outlet, c.a.coffee)
		o, _ = svc.OwnerSummary(ctx, c.a.biz, api.OwnerQuery{Date: day})
		if len(o.LowStock) != 1 || o.LowStock[0].OnHand != "2" || o.LowStock[0].MinStock != "5" {
			t.Fatalf("low stock %+v", o.LowStock)
		}
	})
}
