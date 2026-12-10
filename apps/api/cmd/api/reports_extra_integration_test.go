//go:build integration

package main

// The extra reports (PAR-08) over real Postgres: sales by category, refunds and voids, visitors, and the
// two loyalty reports. The acceptance criterion is reconciliation: every figure agrees with the sales
// summary, the per-product report and the cashier report of the same range.

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	"pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	loyaltyapi "pos/api/internal/modules/loyalty/api"
	"pos/api/internal/platform/tenant"
)

func jakartaRange() (from, to string) {
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	today := time.Now().In(jkt)
	return today.AddDate(0, 0, -1).Format("2006-01-02"), today.Format("2006-01-02")
}

func TestExtraReportsReconcileWithTheStandardOnes(t *testing.T) {
	c := newCashWorld(t)
	shift := c.open(t, c.cashier, 100000)
	// Two sales of 2 x coffee + 1 x tea (55.500 each) and one coffee given back (15.000 + 1.650 tax).
	first := c.mixedSale(t, shift, time.Now().Add(-30*time.Minute))
	c.mixedSale(t, shift, time.Now().Add(-20*time.Minute))
	coffee := first.lines[0]["id"].(uuid.UUID)
	want(t, c.send(t, "refund.create", c.cashier, c.supervisor,
		refundBody(first.id(), shift, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	// Three open bills: one voided whole for customer_cancelled, one voided whole for wrong_input, and on the
	// third only the tea line voided (by the cashier, with the supervisor's approval). A line voided and then
	// the whole order voided is the order's void, like in the cashier report.
	bill, _, _ := c.openBill(t, shift)
	want(t, c.send(t, "order.void", c.supervisor, uuid.Nil, map[string]any{"order_id": bill, "reason_code": "customer_cancelled"}), syncapi.Applied, "")
	bill2, _, _ := c.openBill(t, shift)
	want(t, c.send(t, "order.void", c.supervisor, uuid.Nil, map[string]any{"order_id": bill2, "reason_code": "wrong_input"}), syncapi.Applied, "")
	bill3, _, billTea := c.openBill(t, shift)
	want(t, c.send(t, "order.void", c.cashier, c.supervisor, map[string]any{"order_id": bill3, "line_ids": []uuid.UUID{billTea}, "reason_code": "out_of_stock"}), syncapi.Applied, "")

	svc := reports.New(tenant.New(c.d.App), platform.Business{})
	ctx := context.Background()
	from, to := jakartaRange()
	q := api.SalesQuery{From: from, To: to, ShowProfit: true, ShowExpected: true}
	sum, err := svc.SalesSummary(ctx, c.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	prod, err := svc.SalesByProduct(ctx, c.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := svc.ShiftsCashiers(ctx, c.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("sales by category is the per product total", func(t *testing.T) {
		cat, err := svc.SalesByCategory(ctx, c.a.biz, q)
		if err != nil {
			t.Fatal(err)
		}
		var gross, disc, ref, net int64
		for _, r := range cat.Categories {
			gross += r.GrossSales
			disc += r.Discounts
			ref += r.Refunds
			net += r.NetSales
		}
		if gross != prod.Totals.GrossSales || disc != prod.Totals.Discounts || ref != prod.Totals.Refunds || net != prod.Totals.NetSales {
			t.Fatalf("categories add up to %d/%d/%d/%d, per product %+v", gross, disc, ref, net, prod.Totals)
		}
		if cat.Totals.GrossSales != sum.GrossSales || cat.Totals.Discounts != sum.Discounts || cat.Totals.Refunds != sum.Refunds || cat.Totals.NetSales != sum.NetSales {
			t.Fatalf("category totals %+v, summary %+v", cat.Totals, sum)
		}
		if len(cat.Categories) != 1 || cat.Totals.Qty != "6" || cat.Totals.RefundedQty != "1" {
			t.Fatalf("categories %d, qty %s refunded %s", len(cat.Categories), cat.Totals.Qty, cat.Totals.RefundedQty)
		}
		// A second category splits the rows and they still add up.
		c.exec(t, c.a.biz, `insert into categories (id, business_id, name, sort) values ($1, $2, 'Minuman', 2)`, uuid.New(), c.a.biz)
		c.exec(t, c.a.biz, `update order_lines set category_id = (select id from categories where business_id = $1 and name = 'Minuman')
			where business_id = $1 and variant_id = $2 and status = 'active'`, c.a.biz, c.a.tea)
		cat, _ = svc.SalesByCategory(ctx, c.a.biz, q)
		if len(cat.Categories) != 2 {
			t.Fatalf("%d categories after the split, want 2", len(cat.Categories))
		}
		gross, net = 0, 0
		for _, r := range cat.Categories {
			gross += r.GrossSales
			net += r.NetSales
		}
		if gross != sum.GrossSales || net != sum.NetSales || cat.Categories[0].NetSales < cat.Categories[1].NetSales {
			t.Fatalf("split categories add up to %d/%d, summary %d/%d: %+v", gross, net, sum.GrossSales, sum.NetSales, cat.Categories)
		}
	})

	t.Run("refunds and voids add up to the cashier report", func(t *testing.T) {
		rv, err := svc.VoidsRefunds(ctx, c.a.biz, q)
		if err != nil {
			t.Fatal(err)
		}
		tot := rv.Totals
		if tot.RefundCount != sc.Totals.RefundCount || tot.RefundAmount != sc.Totals.RefundAmount ||
			tot.VoidOrderCount != sc.Totals.VoidCount || tot.VoidLineCount != sc.Totals.VoidedLines || tot.VoidAmount != sc.Totals.VoidAmount {
			t.Fatalf("totals %+v, cashier totals %+v", tot, sc.Totals)
		}
		if tot.RefundItemsValue != sum.Refunds {
			t.Fatalf("refund items value %d, summary refunds %d", tot.RefundItemsValue, sum.Refunds)
		}
		// By hand: one refund of 16.650; two voided orders (50.000 each), one voided line (20.000).
		if tot.RefundCount != 1 || tot.RefundAmount != 16650 || tot.VoidOrderCount != 2 || tot.VoidLineCount != 1 || tot.VoidAmount != 120000 {
			t.Fatalf("totals by hand: %+v", tot)
		}
		if len(rv.Entries) != 4 {
			t.Fatalf("%d entries, want 4: %+v", len(rv.Entries), rv.Entries)
		}
		var sumEntries int64
		for i, e := range rv.Entries {
			if i > 0 && e.OccurredAt.After(rv.Entries[i-1].OccurredAt) {
				t.Fatal("entries are not newest first")
			}
			if e.ActorName == "" || e.OrderNumber == "" || e.OutletName == "" || len(e.Items) == 0 || e.ReasonCode == "" {
				t.Fatalf("entry lacks detail: %+v", e)
			}
			if e.Kind != api.EntryRefund {
				sumEntries += e.Amount
			}
			if e.Kind == api.EntryRefund && (e.ReasonCode != "returned" || e.ApproverName != "Supervisor" || e.ItemsValue != 15000 ||
				len(e.Items) != 1 || e.Items[0].Qty != "1" || e.Items[0].Amount != 15000) {
				t.Fatalf("refund entry %+v", e)
			}
		}
		if sumEntries != tot.VoidAmount {
			t.Fatalf("void entries add up to %d, total %d", sumEntries, tot.VoidAmount)
		}
		reasons := map[string]api.ReasonRow{}
		for _, r := range rv.ByReason {
			reasons[r.Kind+"/"+r.ReasonCode] = r
		}
		for key, w := range map[string][2]int64{
			"refund/returned": {1, 16650}, "void_line/out_of_stock": {1, 20000},
			"void_order/customer_cancelled": {1, 50000}, "void_order/wrong_input": {1, 50000},
		} {
			if r := reasons[key]; r.Count != w[0] || r.Amount != w[1] {
				t.Fatalf("reason %s: %+v; all %+v", key, r, rv.ByReason)
			}
		}
		var byActor int64
		for _, a := range rv.ByActor {
			byActor += a.RefundAmount + a.VoidAmount
			switch a.MemberID {
			case c.cashier:
				if a.RefundCount != 1 || a.VoidLineCount != 1 || a.VoidOrderCount != 0 {
					t.Fatalf("cashier row %+v", a)
				}
			case c.supervisor:
				if a.VoidOrderCount != 2 || a.RefundCount != 0 || a.VoidAmount != 100000 {
					t.Fatalf("supervisor row %+v", a)
				}
			}
		}
		if byActor != tot.RefundAmount+tot.VoidAmount {
			t.Fatalf("actors add up to %d: %+v", byActor, rv.ByActor)
		}
	})

	t.Run("visitors add up to the summary in every grouping", func(t *testing.T) {
		for _, g := range []string{"", api.VisitorByHour, api.VisitorByWeekday, api.VisitorByDay, api.VisitorByMonth} {
			v, err := svc.Visitors(ctx, c.a.biz, api.VisitorQuery{SalesQuery: q, Group: g})
			if err != nil {
				t.Fatalf("%q: %v", g, err)
			}
			var n, total int64
			for _, r := range v.Rows {
				n += r.OrderCount
				total += r.TotalSales
			}
			if n != sum.OrderCount || total != sum.TotalSales || v.Totals.OrderCount != sum.OrderCount || v.Totals.TotalSales != sum.TotalSales {
				t.Fatalf("group %q: %d orders, %d total; summary %d, %d", g, n, total, sum.OrderCount, sum.TotalSales)
			}
			if v.Totals.AverageOrder != (sum.TotalSales+sum.OrderCount/2)/sum.OrderCount {
				t.Fatalf("group %q: average %d", g, v.Totals.AverageOrder)
			}
		}
		h, _ := svc.Visitors(ctx, c.a.biz, api.VisitorQuery{SalesQuery: q, Group: api.VisitorByHour})
		if len(h.Rows) != 24 || h.Group != api.VisitorByHour {
			t.Fatalf("hour rows %d", len(h.Rows))
		}
		// The busiest hour: the local hour of the sales, the earlier one when they straddle an hour.
		jkt, _ := time.LoadLocation("Asia/Jakarta")
		h1 := fmt.Sprintf("%02d", time.Now().Add(-30*time.Minute).In(jkt).Hour())
		h2 := fmt.Sprintf("%02d", time.Now().Add(-20*time.Minute).In(jkt).Hour())
		wantPeak := h1
		if h2 < h1 {
			wantPeak = h2
		}
		if h.Peak != wantPeak {
			t.Fatalf("peak %q, want %q (hours %s and %s)", h.Peak, wantPeak, h1, h2)
		}
		d, _ := svc.Visitors(ctx, c.a.biz, api.VisitorQuery{SalesQuery: q, Group: api.VisitorByDay})
		if len(d.Rows) != 2 || d.Rows[0].Key != from || d.Rows[1].Key != to {
			t.Fatalf("day rows %+v", d.Rows)
		}
		if _, err := svc.Visitors(ctx, c.a.biz, api.VisitorQuery{SalesQuery: q, Group: "minggu"}); err == nil {
			t.Fatal("an unknown grouping was accepted")
		}
	})

	t.Run("another business and an outlet outside see nothing", func(t *testing.T) {
		for _, oq := range []api.SalesQuery{{From: from, To: to}, {From: from, To: to, Outlets: []uuid.UUID{c.a.otherOutlet}}} {
			biz := c.a.biz
			if oq.Outlets == nil {
				biz = c.b.biz
			}
			rv, _ := svc.VoidsRefunds(ctx, biz, oq)
			cat, _ := svc.SalesByCategory(ctx, biz, oq)
			v, _ := svc.Visitors(ctx, biz, api.VisitorQuery{SalesQuery: oq})
			if len(rv.Entries) != 0 || len(cat.Categories) != 0 || v.Totals.OrderCount != 0 || v.Peak != "" {
				t.Fatalf("leak: %d entries, %d categories, %d orders", len(rv.Entries), len(cat.Categories), v.Totals.OrderCount)
			}
		}
	})

	t.Run("every report exports to xlsx and csv", func(t *testing.T) {
		for name, export := range map[string]func(format string) (api.ExportFile, error){
			"category": func(f string) (api.ExportFile, error) { return svc.ExportSalesByCategory(ctx, c.a.biz, f, q) },
			"voids":    func(f string) (api.ExportFile, error) { return svc.ExportVoidsRefunds(ctx, c.a.biz, f, q) },
			"visitors": func(f string) (api.ExportFile, error) {
				return svc.ExportVisitors(ctx, c.a.biz, f, api.VisitorQuery{SalesQuery: q, Group: api.VisitorByWeekday})
			},
		} {
			x, err := export("xlsx")
			if err != nil {
				t.Fatalf("%s xlsx: %v", name, err)
			}
			if f, err := excelize.OpenReader(bytes.NewReader(x.Data)); err != nil || len(f.GetSheetList()) == 0 {
				t.Fatalf("%s xlsx: %v", name, err)
			}
			cs, err := export("csv")
			if err != nil || len(cs.Data) == 0 || cs.ContentType != "text/csv; charset=utf-8" {
				t.Fatalf("%s csv: %v", name, err)
			}
			if _, err := export("pdf"); err == nil {
				t.Fatalf("%s: an unknown format was accepted", name)
			}
		}
	})
}

// A refund counts on the day it was made, not on the day of its sale (reports spec rule 2).
func TestExtraReportsCountARefundOnTheDayOfTheRefund(t *testing.T) {
	c := newCashWorld(t)
	saleShift := c.open(t, c.cashier, 100000)
	s := c.mixedSale(t, saleShift, time.Now().Add(-49*time.Hour))
	want(t, c.closeShift(t, c.owner, saleShift, 120000, ""), syncapi.Applied, "")
	shift := c.open(t, c.cashier, 50000)
	coffee := s.lines[0]["id"].(uuid.UUID)
	want(t, c.send(t, "refund.create", c.cashier, c.supervisor,
		refundBody(s.id(), shift, "wrong_order", 16650, []map[string]any{rline(coffee, "1")}, rpay("cash", 16650))), syncapi.Applied, "")

	svc := reports.New(tenant.New(c.d.App), platform.Business{})
	ctx := context.Background()
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	saleDay := time.Now().Add(-49 * time.Hour).In(jkt).Format("2006-01-02")
	today := time.Now().In(jkt).Format("2006-01-02")

	onSaleDay := api.SalesQuery{From: saleDay, To: saleDay}
	rv, _ := svc.VoidsRefunds(ctx, c.a.biz, onSaleDay)
	cat, _ := svc.SalesByCategory(ctx, c.a.biz, onSaleDay)
	if len(rv.Entries) != 0 || rv.Totals.RefundCount != 0 || cat.Totals.Refunds != 0 || cat.Totals.GrossSales != 50000 {
		t.Fatalf("sale day: %d entries, %+v", len(rv.Entries), cat.Totals)
	}
	onToday := api.SalesQuery{From: today, To: today}
	rv, _ = svc.VoidsRefunds(ctx, c.a.biz, onToday)
	cat, _ = svc.SalesByCategory(ctx, c.a.biz, onToday)
	sum, _ := svc.SalesSummary(ctx, c.a.biz, onToday)
	if len(rv.Entries) != 1 || rv.Entries[0].ReasonCode != "wrong_order" || rv.Totals.RefundItemsValue != 15000 ||
		cat.Totals.Refunds != 15000 || cat.Totals.GrossSales != 0 || cat.Totals.NetSales != sum.NetSales {
		t.Fatalf("refund day: %+v, category %+v, summary %+v", rv.Entries, cat.Totals, sum)
	}
}

// The hour, weekday and day of a visit follow the business time zone: the same sale is at 23.30 on a
// Wednesday in WIB, 00.30 on the Thursday in WITA and 01.30 in WIT.
func TestExtraVisitorsFollowTheBusinessZone(t *testing.T) {
	w := newSalesWorld(t)
	// 16:30Z on Wed 2 Dec 2026.
	w.pushOK(t, w.a, summarySale(w.a, time.Date(2026, 12, 2, 16, 30, 0, 0, time.UTC), false, 10000, 0, 1100, 11100, 0, lineSpec{10000, 0}))
	svc := reports.New(tenant.New(w.d.App), platform.Business{})
	ctx := context.Background()
	for _, z := range []struct {
		zone, hour, weekday, day string
	}{
		{"Asia/Jakarta", "23", "3", "2026-12-02"},
		{"Asia/Makassar", "00", "4", "2026-12-03"},
		{"Asia/Jayapura", "01", "4", "2026-12-03"},
	} {
		w.exec(t, w.a.biz, `update businesses set timezone = $2 where id = $1`, w.a.biz, z.zone)
		for _, g := range []struct{ group, key string }{
			{api.VisitorByHour, z.hour}, {api.VisitorByWeekday, z.weekday}, {api.VisitorByDay, z.day}, {api.VisitorByMonth, "2026-12"},
		} {
			v, err := svc.Visitors(ctx, w.a.biz, api.VisitorQuery{SalesQuery: api.SalesQuery{From: "2026-12-01", To: "2026-12-04"}, Group: g.group})
			if err != nil {
				t.Fatalf("%s %s: %v", z.zone, g.group, err)
			}
			if v.Timezone != z.zone || v.Peak != g.key || v.Totals.OrderCount != 1 || v.Totals.TotalSales != 11100 {
				t.Fatalf("%s by %s: timezone %s, peak %q (want %q), %+v", z.zone, g.group, v.Timezone, v.Peak, g.key, v.Totals)
			}
			var at int64
			for _, r := range v.Rows {
				if r.Key == g.key {
					at = r.OrderCount
				} else if r.OrderCount != 0 {
					t.Fatalf("%s by %s: a visit also in %q", z.zone, g.group, r.Key)
				}
			}
			if at != 1 {
				t.Fatalf("%s by %s: %d visits in %q, want 1", z.zone, g.group, at, g.key)
			}
		}
		// The day of the visit is the day the standard summary counts it on.
		if n := w.summary(t, w.a.biz, z.day, z.day, nil).OrderCount; n != 1 {
			t.Fatalf("%s: the summary has %d orders on %s", z.zone, n, z.day)
		}
	}
}

func TestExtraLoyaltyReportsReconcileAndNeedTheModule(t *testing.T) {
	r := newLoyaltyRig(t)
	ctx := context.Background()
	svc := reports.New(tenant.New(r.d.App), platform.Business{})
	from, to := jakartaRange()

	// A sale of a member with a 10% promo (5.000 off 50.000), a sale of the member without, one of nobody.
	id := uuid.New()
	if _, err := r.svc.CreatePromo(ctx, r.a.biz, id, loyaltyapi.PromoInput{Name: "Diskon 10%", Active: true, DaysMask: 127, Scope: "order", RewardKind: "percent", RewardValue: 1000}, loyaltyapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	promoSale := r.a.sale()
	discountOn(promoSale, r.a.cashier, loyaltyapi.ReasonPromoPrefix+id.String(), "percent", 1000)
	promoSale.order["customer_id"] = r.cust
	want(t, r.push(t, r.a, r.a.cashier, promoSale), syncapi.Applied, "")
	r.saleFor(t, r.cust)
	want(t, r.push(t, r.a, r.a.cashier, r.a.sale()), syncapi.Applied, "")
	r.dispatch(t)
	if _, err := r.svc.Adjust(ctx, r.a.biz, r.cust, uuid.New(), -2, "koreksi", loyaltyapi.Actor{}); err != nil {
		t.Fatal(err)
	}

	sum, err := svc.SalesSummary(ctx, r.a.biz, api.SalesQuery{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	pu, err := r.svc.PromoUsage(ctx, r.a.biz, loyaltyapi.ReportQuery{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if len(pu.Promos) != 1 || pu.Promos[0].PromoID == nil || *pu.Promos[0].PromoID != id || pu.Promos[0].Name != "Diskon 10%" ||
		pu.Promos[0].OrderCount != 1 || pu.Promos[0].Discount != 5000 {
		t.Fatalf("promo usage %+v", pu)
	}
	if pu.Totals.OrderCount != 1 || pu.Totals.Discount != 5000 || pu.Totals.Discount != sum.Discounts {
		t.Fatalf("promo totals %+v, summary discounts %d", pu.Totals, sum.Discounts)
	}
	if none, _ := r.svc.PromoUsage(ctx, r.a.biz, loyaltyapi.ReportQuery{From: from, To: to, Outlets: []uuid.UUID{r.a.otherOutlet}}); len(none.Promos) != 0 || none.Totals.OrderCount != 0 {
		t.Fatalf("promo usage of another outlet: %+v", none)
	}

	pr, err := r.svc.PointsReport(ctx, r.a.biz, loyaltyapi.ReportQuery{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	balance, _ := r.points(t, r.cust)
	if len(pr.Members) != 1 || pr.Members[0].CustomerID != r.cust || pr.Members[0].Balance != balance {
		t.Fatalf("points members %+v, balance %d", pr.Members, balance)
	}
	if pr.Earned <= 0 || pr.Adjusted != -2 || pr.Net != pr.Earned+pr.Redeemed+pr.Reversed+pr.Restored+pr.Adjusted || pr.Net != balance ||
		pr.OutstandingPoints != balance || pr.OutstandingMembers != 1 || pr.OutstandingValue != balance*100 {
		t.Fatalf("points report %+v, balance %d", pr, balance)
	}
	if pr.Members[0].Net != pr.Net || pr.Timezone != "Asia/Jakarta" {
		t.Fatalf("member net %d, report %+v", pr.Members[0].Net, pr)
	}
	// A range before everything: nothing in it, but what customers hold now is still shown.
	old, _ := r.svc.PointsReport(ctx, r.a.biz, loyaltyapi.ReportQuery{From: "2020-01-01", To: "2020-01-31"})
	if len(old.Members) != 0 || old.Net != 0 || old.OutstandingPoints != balance {
		t.Fatalf("old range %+v", old)
	}

	t.Run("a business without the module gets 409", func(t *testing.T) {
		if _, err := r.svc.PromoUsage(ctx, r.b.biz, loyaltyapi.ReportQuery{From: from, To: to}); !loyaltyCode(err, "module_not_active") {
			t.Fatalf("promo usage: %v", err)
		}
		if _, err := r.svc.PointsReport(ctx, r.b.biz, loyaltyapi.ReportQuery{From: from, To: to}); !loyaltyCode(err, "module_not_active") {
			t.Fatalf("points report: %v", err)
		}
	})
	t.Run("bad ranges are refused", func(t *testing.T) {
		for _, q := range []loyaltyapi.ReportQuery{{From: "kemarin", To: to}, {From: to, To: from}, {From: "2020-01-01", To: "2026-12-31"}} {
			if _, err := r.svc.PointsReport(ctx, r.a.biz, q); err == nil {
				t.Fatalf("%+v was accepted", q)
			}
		}
	})
	t.Run("the renderer writes the tables as xlsx and csv", func(t *testing.T) {
		tables := []api.Table{{Title: "Per pelanggan", Headers: []string{"Pelanggan", "Saldo"}, Rows: [][]any{{"Bu Sari", int64(3)}, {"=SUM(A1)", nil}}}}
		x, err := svc.Render("xlsx", "laporan-uji", tables)
		if err != nil || x.FileName != "laporan-uji.xlsx" {
			t.Fatalf("xlsx: %v %+v", err, x.FileName)
		}
		if f, err := excelize.OpenReader(bytes.NewReader(x.Data)); err != nil || len(f.GetSheetList()) != 1 {
			t.Fatalf("xlsx: %v", err)
		}
		cs, err := svc.Render("csv", "laporan-uji", tables)
		if err != nil || !bytes.Contains(cs.Data, []byte("'=SUM(A1)")) {
			t.Fatalf("csv %q: %v", cs.Data, err)
		}
	})
}
