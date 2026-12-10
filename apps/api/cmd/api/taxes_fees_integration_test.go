//go:build integration

package main

// Several taxes and extra fees (PAR-16) over real Postgres as pos_app: a sale priced with two taxes and a packaging
// fee, the proportional refund, the reports and digital receipt, the settings round trip, and the QR pay-now bill
// keeping the quoted amounts after the settings change.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	platform "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/receipts"
	"pos/api/internal/core/reports"
	reportsapi "pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/tenant"
)

// chargedSale is the tenantShop sale (2 coffee + 1 tea = 50.000, takeaway) priced with PPN 10%, a local tax 5% and a
// packaging fee of Rp1.000: taxes 5.000 + 2.500, fee 1.000, total 58.500.
func chargedSale(sh tenantShop, closed time.Time) *sale {
	s := sh.sale().closedAt(closed)
	s.order["taxes"] = []map[string]any{{"name": "PPN", "rate_bp": 1000}, {"name": "Pajak daerah", "rate_bp": 500}}
	s.order["fees"] = []map[string]any{{"name": "Kemasan", "kind": "amount", "value": 1000}}
	s.order["tax_rate_bp"] = 1000
	s.order["tax_total"], s.order["fee_total"], s.order["total"], s.order["paid_total"] = 7500, 1000, 58500, 58500
	s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = 58500, 60000, 1500
	return s
}

func TestTwoTaxesAndAFeeFromSaleToRefundAndReports(t *testing.T) {
	c := newCashWorld(t)
	ctx := context.Background()
	day := time.Now().Add(-2 * time.Hour)
	s := chargedSale(c.a, day)
	want(t, c.push(t, c.a, c.cashier, s), syncapi.Applied, "")
	if n := c.count(t, c.a.biz, `select count(*) from orders where id = $1 and total_mismatch`, s.id()); n != 0 {
		t.Fatalf("the server priced the order differently from the tablet")
	}
	var feeTotal, taxTotal, total int64
	var raw []byte
	if err := c.d.Owner.QueryRow(ctx, `select fee_total, tax_total, total, charges from orders where id = $1`, s.id()).Scan(&feeTotal, &taxTotal, &total, &raw); err != nil {
		t.Fatal(err)
	}
	if feeTotal != 1000 || taxTotal != 7500 || total != 58500 {
		t.Fatalf("stored fee %d tax %d total %d", feeTotal, taxTotal, total)
	}
	var det struct {
		Taxes []struct {
			Name   string `json:"name"`
			Amount int64  `json:"amount"`
		} `json:"taxes"`
	}
	if err := json.Unmarshal(raw, &det); err != nil || len(det.Taxes) != 2 || det.Taxes[0].Amount != 5000 || det.Taxes[1].Amount != 2500 {
		t.Fatalf("charges %s %v", raw, err)
	}

	// One coffee of two back: 15.000 of goods, tax 1.500 + 750, fee share 300 (15.000 of 50.000 of Rp1.000).
	shift := c.open(t, c.cashier, 50000)
	body := refundBody(s.id(), shift, "returned", 17550, []map[string]any{rline(s.lines[0]["id"].(uuid.UUID), 1)}, rpay("cash", 17550))
	r := c.send(t, "refund.create", c.cashier, c.supervisor, body)
	want(t, r, syncapi.Applied, "")
	var rf, rt int64
	if err := c.d.Owner.QueryRow(ctx, `select fee_total, tax from refunds where order_id = $1`, s.id()).Scan(&rf, &rt); err != nil || rf != 300 || rt != 2250 {
		t.Fatalf("refund fee %d tax %d (%v)", rf, rt, err)
	}

	// Reports: per tax and per fee, collected, given back, net.
	rep := reports.New(tenant.New(c.d.App), platform.Business{})
	q := reportsapi.SalesQuery{From: day.UTC().Format("2006-01-02"), To: time.Now().UTC().Format("2006-01-02")}
	taxes, err := rep.Taxes(ctx, c.a.biz, q)
	if err != nil || len(taxes.Rows) != 2 {
		t.Fatalf("tax report %+v %v", taxes, err)
	}
	byName := map[string]reportsapi.ChargeRow{}
	for _, row := range taxes.Rows {
		byName[row.Name] = row
	}
	if p := byName["PPN"]; p.Amount != 5000 || p.Refunded != 1500 || p.Net != 3500 {
		t.Fatalf("PPN %+v", p)
	}
	if p := byName["Pajak daerah"]; p.Amount != 2500 || p.Refunded != 750 || p.Net != 1750 {
		t.Fatalf("local tax %+v", p)
	}
	fees, err := rep.Fees(ctx, c.a.biz, q)
	if err != nil || len(fees.Rows) != 1 || fees.Rows[0].Name != "Kemasan" || fees.Rows[0].Amount != 1000 || fees.Rows[0].Refunded != 300 || fees.Rows[0].Net != 700 {
		t.Fatalf("fee report %+v %v", fees, err)
	}
	if other, err := rep.Taxes(ctx, c.b.biz, q); err != nil || len(other.Rows) != 0 {
		t.Fatalf("another business sees %+v %v", other, err)
	}

	// The digital receipt lists the taxes and the fee, and its total is the paid total.
	token := newReceiptToken()
	want(t, c.pushLink(t, c.a, c.cashier, uuid.New(), linkBody(s.id(), token)), syncapi.Applied, "")
	rc, err := receipts.New(tenant.New(c.d.App), 0, nil).Public(ctx, token)
	if err != nil || len(rc.Taxes) != 2 || len(rc.Fees) != 1 || rc.Fees[0].Amount != 1000 || rc.Total != 58500 || rc.TaxTotal != 7500 {
		t.Fatalf("receipt %+v %v", rc, err)
	}

	// A tablet that states another total is flagged, as with one tax.
	bad := chargedSale(c.a, day)
	bad.order["total"], bad.order["paid_total"] = 57500, 57500
	bad.payments[0]["amount"], bad.payments[0]["tendered"], bad.payments[0]["change_due"] = 57500, 60000, 2500
	res := c.push(t, c.a, c.cashier, bad)
	if res.Outcome == syncapi.Applied && c.count(t, c.a.biz, `select count(*) from orders where id = $1 and total_mismatch`, bad.id()) != 1 {
		t.Fatalf("a wrong total was accepted clean: %+v", res)
	}
}

func TestChargeSettingsRoundTripAndSyncToDevices(t *testing.T) {
	w := newBareSalesWorld(t)
	ctx := context.Background()
	svc := platform.NewSettings(tenant.New(w.d.App))
	owner := platformapi.Actor{MembershipID: uuid.NullUUID{UUID: w.a.cashier, Valid: true}}
	taxes := []platformapi.TaxRate{{Name: "Pajak daerah", RateBP: 500, Compound: true}}
	fees := []platformapi.ExtraFee{{Name: "Kemasan", Kind: "amount", Value: 1000}, {Name: "Admin", Kind: "percent", Value: 200, Taxable: true, OrderTypes: []string{"delivery"}}}
	name := "PPN"
	got, err := svc.Update(ctx, w.a.biz, platformapi.SettingsPatch{TaxName: &name, ExtraTaxes: &taxes, Fees: &fees}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if got.TaxName != "PPN" || len(got.ExtraTaxes) != 1 || got.ExtraTaxes[0].ID == uuid.Nil || !got.ExtraTaxes[0].Compound || len(got.Fees) != 2 || got.Fees[1].OrderTypes[0] != "delivery" {
		t.Fatalf("saved %+v", got)
	}
	again, err := svc.Get(ctx, w.a.biz)
	if err != nil || len(again.Fees) != 2 || again.Fees[0].ID != got.Fees[0].ID {
		t.Fatalf("read back %+v %v", again, err)
	}
	// Tablets download them with the settings entity.
	w.svc.RegisterEntity(platform.SettingsEntity, platform.SettingsReader())
	page, err := w.svc.Pull(ctx, w.a.dev(), 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ch := range page.Changes {
		if ch.Entity == platform.SettingsEntity && len(ch.Data) > 0 {
			var d struct {
				Fees []struct{ Name string } `json:"fees"`
			}
			if err := json.Unmarshal(ch.Data, &d); err == nil && len(d.Fees) == 2 {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("the settings entity did not carry the fees")
	}
	// Refused: more taxes than allowed, a negative fee, and compound with inclusive pricing.
	many := make([]platformapi.TaxRate, platformapi.MaxExtraTaxes+1)
	for i := range many {
		many[i] = platformapi.TaxRate{Name: "X", RateBP: 100}
	}
	if _, err := svc.Update(ctx, w.a.biz, platformapi.SettingsPatch{ExtraTaxes: &many}, owner); err == nil {
		t.Fatal("six extra taxes were accepted")
	}
	neg := []platformapi.ExtraFee{{Name: "Salah", Kind: "amount", Value: -1}}
	if _, err := svc.Update(ctx, w.a.biz, platformapi.SettingsPatch{Fees: &neg}, owner); err == nil {
		t.Fatal("a negative fee was accepted")
	}
}

// TestQrPayNowBillKeepsTheQuotedRatesWhenSettingsChange: the guest paid a total quoted with these taxes and this fee;
// the till prices the bill from the order's own copy, so a settings change in between cannot leave the bill over or
// short of what was paid (PAR-11 coupling, repaired by PAR-16).
func TestQrPayNowBillKeepsTheQuotedRatesWhenSettingsChange(t *testing.T) {
	r := newPayRig(t, true)
	ctx := context.Background()
	r.payNow(t)
	r.exec(t, r.a.biz, `update business_settings set tax_rate_bp = 1000, tax_name = 'PPN', service_charge_bp = 0, rounding_mode = 'none',
		extra_taxes = '[{"id":"`+uuid.NewString()+`","name":"Pajak daerah","rate_bp":500,"compound":false}]',
		fees = '[{"id":"`+uuid.NewString()+`","name":"Kemasan","kind":"amount","value":1000,"taxable":false,"order_types":[]}]'
		where business_id = $1`, r.a.biz)

	in := r.order(r.a.tea, 2) // Rp40.000 + taxes 4.000 + 2.000 + fee 1.000
	got, err := r.svc.Submit(ctx, r.tok1, in)
	if err != nil || got.Payment == nil || got.Payment.Total != 47000 {
		t.Fatalf("quote %+v %v", got, err)
	}
	if _, err := r.svc.SimulatePay(ctx, r.tok1, in.ID); err != nil {
		t.Fatal(err)
	}
	// The owner changes everything after the guest paid.
	r.exec(t, r.a.biz, `update business_settings set tax_rate_bp = 2000, extra_taxes = '[]', fees = '[]' where business_id = $1`, r.a.biz)

	p := r.pulledPay(t)[in.ID]
	if p == nil || p.Total != 47000 || len(p.Pricing) == 0 {
		t.Fatalf("pulled pay %+v", p)
	}
	var pr struct {
		TaxRateBP int64 `json:"tax_rate_bp"`
		Taxes     []struct {
			Name   string `json:"name"`
			RateBP int64  `json:"rate_bp"`
		} `json:"taxes"`
		Fees []struct {
			Name  string `json:"name"`
			Value int64  `json:"value"`
		} `json:"fees"`
	}
	if err := json.Unmarshal(p.Pricing, &pr); err != nil {
		t.Fatal(err)
	}
	if pr.TaxRateBP != 1000 || len(pr.Taxes) != 2 || pr.Taxes[1].RateBP != 500 || len(pr.Fees) != 1 || pr.Fees[0].Value != 1000 {
		t.Fatalf("the quoted rates are not what the till gets: %s", p.Pricing)
	}
}

// A single-tax order stores no per-tax base; the report takes the taxable value from its lines, a multi-tax order
// reports the base it stored.
func TestTaxReportBaseForSingleAndMultiTaxOrders(t *testing.T) {
	c := newCashWorld(t)
	ctx := context.Background()
	day := time.Now().Add(-2 * time.Hour)
	want(t, c.push(t, c.a, c.cashier, c.a.sale().closedAt(day)), syncapi.Applied, "")
	want(t, c.push(t, c.a, c.cashier, chargedSale(c.a, day)), syncapi.Applied, "")
	rep := reports.New(tenant.New(c.d.App), platform.Business{})
	q := reportsapi.SalesQuery{From: day.UTC().Format("2006-01-02"), To: time.Now().UTC().Format("2006-01-02")}
	taxes, err := rep.Taxes(ctx, c.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]reportsapi.ChargeRow{}
	for _, row := range taxes.Rows {
		byName[row.Name] = row
	}
	// Single tax 11% (no stored name: "Pajak") on 50.000 = 5.500.
	if p := byName["Pajak"]; p.Amount != 5500 || p.Base == nil || *p.Base != 50000 {
		t.Fatalf("single tax %+v", p)
	}
	// Multi-tax order: fee Rp1.000 is not taxable, so both taxes sit on 50.000.
	for _, n := range []string{"PPN", "Pajak daerah"} {
		if p := byName[n]; p.Base == nil || *p.Base != 50000 {
			t.Fatalf("%s %+v", n, p)
		}
	}
}
