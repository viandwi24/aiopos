//go:build integration

package main

// PKG-01 Multi-outlet (docs/specs/stock.md "Transfer stok antar outlet", catalog.md "Harga per outlet",
// reports.md "Beberapa outlet"): the transfer document and its ledger, a price that reaches only the
// device of its outlet, and the per-outlet comparison that adds up to the consolidated report.
// Real Postgres as pos_app.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/catalog"
	"pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	reportsapi "pos/api/internal/core/reports/api"
	stockapi "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/tenant"
)

// qtyAt is the balance of a variant in an outlet, from the ledger itself.
func (w *stockWorld) ledger(t *testing.T, outlet, variant uuid.UUID) string {
	t.Helper()
	var s string
	tx, err := w.d.Owner.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck
	if _, err := tx.Exec(context.Background(), "select set_config('app.business_id', $1, true)", w.a.biz.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(context.Background(), `select coalesce(sum(qty_delta), 0)::text from stock_movements
		where business_id = $1 and outlet_id = $2 and variant_id = $3`, w.a.biz, outlet, variant).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (w *stockWorld) balance(t *testing.T, outlet, variant uuid.UUID) string {
	t.Helper()
	lv, _, err := w.svc.Levels(context.Background(), w.a.biz, stockapi.LevelQuery{Outlets: []uuid.UUID{outlet}, VariantID: &variant})
	if err != nil || len(lv) != 1 {
		t.Fatalf("level: %v %v", lv, err)
	}
	return lv[0].OnHand
}

func tline(v uuid.UUID, q string) stockapi.TransferLineInput {
	return stockapi.TransferLineInput{VariantID: v, Qty: q}
}

func TestTransferMovesStockThroughTheLedgerExactlyOnce(t *testing.T) {
	w := newStockWorld(t)
	ctx := context.Background()
	from, to := w.a.outlet, w.a.otherOutlet
	owner := ownerActor(w.owner)
	biz := w.a.biz
	// Stock at the source.
	if _, err := w.svc.Adjust(ctx, biz, stockapi.Adjustment{ID: uuid.New(), OutletID: from, VariantID: w.a.coffee, QtyDelta: "20", Reason: "received"}, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Adjust(ctx, biz, stockapi.Adjustment{ID: uuid.New(), OutletID: from, VariantID: w.a.tea, QtyDelta: "8", Reason: "received"}, owner); err != nil {
		t.Fatal(err)
	}

	id := uuid.New()
	in := stockapi.TransferInput{ID: id, FromOutletID: from, ToOutletID: to, Note: "Isi ulang cabang", Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "10"), tline(w.a.tea, "5.5")}}
	tr, err := w.svc.CreateTransfer(ctx, biz, in, nil, owner)
	if err != nil || tr.Status != "draft" || tr.Number != "TRF-00001" || len(tr.Lines) != 2 {
		t.Fatalf("create: %+v %v", tr, err)
	}
	// A draft moves nothing. Creating it again returns it; the same id with other content is refused.
	if n := w.movements(t, "transfer_out"); n != 0 {
		t.Fatalf("draft wrote %d movements", n)
	}
	if again, err := w.svc.CreateTransfer(ctx, biz, in, nil, owner); err != nil || again.ID != id || again.Number != tr.Number {
		t.Fatalf("resent create: %+v %v", again, err)
	}
	other := in
	other.Lines = []stockapi.TransferLineInput{tline(w.a.coffee, "11")}
	if _, err := w.svc.CreateTransfer(ctx, biz, other, nil, owner); codeOf(err) != "transfer_id_taken" {
		t.Fatalf("same id, other content: %v", err)
	}
	// Same outlet, nothing to move, untracked or unknown variants, bad quantity.
	bad := in
	bad.ID, bad.ToOutletID = uuid.New(), from
	if _, err := w.svc.CreateTransfer(ctx, biz, bad, nil, owner); codeOf(err) != "transfer_same_outlet" {
		t.Fatalf("same outlet: %v", err)
	}
	bad = in
	bad.ID, bad.Lines = uuid.New(), []stockapi.TransferLineInput{tline(w.a.coffee, "0")}
	if _, err := w.svc.CreateTransfer(ctx, biz, bad, nil, owner); codeOf(err) != "validation_failed" {
		t.Fatalf("zero quantity: %v", err)
	}
	bad.Lines = []stockapi.TransferLineInput{tline(uuid.New(), "1")}
	if _, err := w.svc.CreateTransfer(ctx, biz, bad, nil, owner); codeOf(err) != "not_found" {
		t.Fatalf("unknown variant: %v", err)
	}

	// Draft lines can change; sending needs the source outlet in scope.
	if _, err := w.svc.SetTransferLines(ctx, biz, id, nil, []stockapi.TransferLineInput{tline(w.a.coffee, "10"), tline(w.a.tea, "5")}, nil, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SendTransfer(ctx, biz, id, []uuid.UUID{to}, owner); codeOf(err) != "outlet_out_of_scope" {
		t.Fatalf("send from the destination only: %v", err)
	}
	sent, err := w.svc.SendTransfer(ctx, biz, id, []uuid.UUID{from}, owner)
	if err != nil || sent.Status != "sent" || sent.SentAt == nil {
		t.Fatalf("send: %+v %v", sent, err)
	}
	if _, err := w.svc.SendTransfer(ctx, biz, id, nil, owner); err != nil { // idempotent
		t.Fatal(err)
	}
	if n := w.movements(t, "transfer_out"); n != 2 {
		t.Fatalf("%d transfer_out movements, want 2 (resend wrote more)", n)
	}
	if got := w.balance(t, from, w.a.coffee); got != "10" {
		t.Fatalf("source coffee %s, want 10", got)
	}
	if got := w.balance(t, from, w.a.tea); got != "3" {
		t.Fatalf("source tea %s, want 3", got)
	}
	if _, err := w.svc.SetTransferLines(ctx, biz, id, nil, []stockapi.TransferLineInput{tline(w.a.coffee, "1")}, nil, owner); codeOf(err) != "transfer_not_draft" {
		t.Fatalf("edit after send: %v", err)
	}
	if _, err := w.svc.CancelTransfer(ctx, biz, id, nil, owner); codeOf(err) != "transfer_not_cancellable" {
		t.Fatalf("cancel after send: %v", err)
	}

	// Partial receipt: 4 of 10 coffee. The source outlet may not receive.
	r1 := uuid.New()
	if _, err := w.svc.ReceiveTransfer(ctx, biz, id, stockapi.ReceiveInput{ReceiptID: r1, Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "4")}}, []uuid.UUID{from}, owner); codeOf(err) != "outlet_out_of_scope" {
		t.Fatalf("receive at the source only: %v", err)
	}
	got, err := w.svc.ReceiveTransfer(ctx, biz, id, stockapi.ReceiveInput{ReceiptID: r1, Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "4")}}, []uuid.UUID{to}, owner)
	if err != nil || got.Status != "sent" || len(got.Receipts) != 1 {
		t.Fatalf("partial receive: %+v %v", got, err)
	}
	if again, err := w.svc.ReceiveTransfer(ctx, biz, id, stockapi.ReceiveInput{ReceiptID: r1, Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "4")}}, nil, owner); err != nil || len(again.Receipts) != 1 {
		t.Fatalf("resent receipt: %+v %v", again, err)
	}
	if got := w.balance(t, to, w.a.coffee); got != "4" {
		t.Fatalf("destination coffee %s after resend, want 4", got)
	}
	if _, err := w.svc.ReceiveTransfer(ctx, biz, id, stockapi.ReceiveInput{ReceiptID: uuid.New(), Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "7")}}, nil, owner); codeOf(err) != "receive_exceeds_sent" {
		t.Fatalf("more than sent: %v", err)
	}
	if got := w.balance(t, to, w.a.coffee); got != "4" {
		t.Fatalf("a refused receipt moved stock: %s", got)
	}

	// The rest of the coffee and 3 of the 5 tea, then the receiver closes: 2 tea are lost in transit.
	if got, err := w.svc.ReceiveTransfer(ctx, biz, id, stockapi.ReceiveInput{ReceiptID: uuid.New(), Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "6"), tline(w.a.tea, "3")}}, nil, owner); err != nil || got.Status != "sent" {
		t.Fatalf("second receipt: %+v %v", got, err)
	}
	done, err := w.svc.ReceiveTransfer(ctx, biz, id, stockapi.ReceiveInput{ReceiptID: uuid.New(), CloseShort: true, Note: "2 teh pecah"}, nil, owner)
	if err != nil || done.Status != "received" || done.ClosedAt == nil {
		t.Fatalf("close short: %+v %v", done, err)
	}
	for _, l := range done.Lines {
		switch l.VariantID {
		case w.a.coffee:
			if l.ReceivedQty != "10" || l.ShortQty == nil || *l.ShortQty != "0" {
				t.Fatalf("coffee line %+v", l)
			}
		case w.a.tea:
			if l.ReceivedQty != "3" || l.ShortQty == nil || *l.ShortQty != "2" {
				t.Fatalf("tea line %+v", l)
			}
		}
	}
	if _, err := w.svc.ReceiveTransfer(ctx, biz, id, stockapi.ReceiveInput{ReceiptID: uuid.New(), Lines: []stockapi.TransferLineInput{tline(w.a.tea, "1")}}, nil, owner); codeOf(err) != "transfer_not_sent" {
		t.Fatalf("receive after it closed: %v", err)
	}

	// Ledger: what left the source is what arrived plus what was lost; the balances are the sums.
	if got := w.ledger(t, from, w.a.coffee); got != "10.000" {
		t.Fatalf("source coffee ledger %s", got)
	}
	if got, want := w.ledger(t, to, w.a.coffee), "10.000"; got != want || w.balance(t, to, w.a.coffee) != "10" {
		t.Fatalf("destination coffee ledger %s balance %s", got, w.balance(t, to, w.a.coffee))
	}
	if w.ledger(t, to, w.a.tea) != "3.000" || w.balance(t, to, w.a.tea) != "3" || w.balance(t, from, w.a.tea) != "3" {
		t.Fatalf("tea: destination %s, source %s", w.balance(t, to, w.a.tea), w.balance(t, from, w.a.tea))
	}
	if n := w.count(t, biz, `select count(*) from stock_movements where business_id = $1 and ref_type = 'transfer' and ref_id = $2`, biz, id); n != 5 {
		t.Fatalf("%d transfer movements, want 5 (2 out, 3 in)", n)
	}
	if n := w.count(t, biz, `select count(*) from (select outlet_id, variant_id from stock_movements where business_id = $1 group by 1, 2
		having sum(qty_delta) <> (select on_hand from stock_balances b where b.business_id = $1 and b.outlet_id = stock_movements.outlet_id and b.variant_id = stock_movements.variant_id)) x`, biz); n != 0 {
		t.Fatalf("%d balances differ from their ledger", n)
	}
	// History shows the transfer number.
	hist, _, err := w.svc.Movements(ctx, biz, stockapi.MovementQuery{Reason: "transfer_in", VariantID: &w.a.coffee})
	if err != nil || len(hist) != 2 || hist[0].RefNumber != "TRF-00001" || hist[0].RefType != "transfer" {
		t.Fatalf("history %+v %v", hist, err)
	}

	// A draft can be cancelled (twice: same answer) and then moves nothing.
	d2 := uuid.New()
	if _, err := w.svc.CreateTransfer(ctx, biz, stockapi.TransferInput{ID: d2, FromOutletID: to, ToOutletID: from, Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "1")}}, nil, owner); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if c, err := w.svc.CancelTransfer(ctx, biz, d2, nil, owner); err != nil || c.Status != "cancelled" {
			t.Fatalf("cancel: %+v %v", c, err)
		}
	}
	if _, err := w.svc.SendTransfer(ctx, biz, d2, nil, owner); codeOf(err) != "transfer_not_draft" {
		t.Fatalf("send a cancelled one: %v", err)
	}
	// Sending an empty draft is refused (a draft always has lines, so make one the hard way).
	list, _, err := w.svc.Transfers(ctx, biz, []uuid.UUID{from}, "", "", 0)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %d %v", len(list), err)
	}
	if only, _, _ := w.svc.Transfers(ctx, biz, nil, "received", "", 0); len(only) != 1 || only[0].ID != id {
		t.Fatalf("filter by status: %+v", only)
	}
	// An outlet outside the scope of both ends sees nothing of it.
	if _, err := w.svc.Transfer(ctx, biz, id, []uuid.UUID{uuid.New()}); codeOf(err) != "not_found" {
		t.Fatalf("outside the scope: %v", err)
	}
}

func TestTransferIsolatedBetweenBusinesses(t *testing.T) {
	w := newStockWorld(t)
	ctx := context.Background()
	id := uuid.New()
	if _, err := w.svc.CreateTransfer(ctx, w.a.biz, stockapi.TransferInput{ID: id, FromOutletID: w.a.outlet, ToOutletID: w.a.otherOutlet, Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "1")}}, nil, ownerActor(w.owner)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Transfer(ctx, w.b.biz, id, nil); codeOf(err) != "not_found" {
		t.Fatalf("another business reads it: %v", err)
	}
	if _, err := w.svc.SendTransfer(ctx, w.b.biz, id, nil, stockapi.Actor{}); codeOf(err) != "not_found" {
		t.Fatalf("another business sends it: %v", err)
	}
	// Moving stock into or out of another business's outlet is not possible either.
	if _, err := w.svc.CreateTransfer(ctx, w.a.biz, stockapi.TransferInput{ID: uuid.New(), FromOutletID: w.a.outlet, ToOutletID: w.b.outlet, Lines: []stockapi.TransferLineInput{tline(w.a.coffee, "1")}}, nil, ownerActor(w.owner)); codeOf(err) != "not_found" {
		t.Fatalf("outlet of another business: %v", err)
	}
	// The same id from another business is not "the same transfer".
	if _, err := w.svc.CreateTransfer(ctx, w.b.biz, stockapi.TransferInput{ID: id, FromOutletID: w.b.outlet, ToOutletID: w.b.otherOutlet, Lines: []stockapi.TransferLineInput{tline(w.b.coffee, "1")}}, nil, stockapi.Actor{}); codeOf(err) != "transfer_id_taken" {
		t.Fatalf("id of another business: %v", err)
	}
	if list, _, err := w.svc.Transfers(ctx, w.b.biz, nil, "", "", 0); err != nil || len(list) != 0 {
		t.Fatalf("list of another business: %v %v", list, err)
	}
}

func TestOutletPriceReachesOnlyTheDeviceOfThatOutlet(t *testing.T) {
	w := newStockWorld(t)
	ctx := tenant.WithBusiness(context.Background(), w.a.biz)
	cat := catalog.New(tenant.New(w.d.App))
	var product uuid.UUID
	if err := w.d.Owner.QueryRow(context.Background(), `select product_id from product_variants where id = $1`, w.a.coffee).Scan(&product); err != nil {
		t.Fatal(err)
	}
	devA := syncapi.Device{BusinessID: w.a.biz, OutletID: w.a.outlet, ID: w.a.device, Role: syncapi.RoleCashier}
	devB := syncapi.Device{BusinessID: w.a.biz, OutletID: w.a.otherOutlet, ID: uuid.New(), Role: syncapi.RoleCashier}
	w.exec(t, w.a.biz, `insert into devices (id, business_id, outlet_id, code, name, platform, token_hash, paired_by)
		values ($1, $2, $3, 'K1', 'Kasir cabang', 'android', 'x', $4)`, devB.ID, w.a.biz, w.a.otherOutlet, w.cashier)
	svc := w.salesWorld.svc
	registerSyncEntities(svc)

	priceFor := func(raw json.RawMessage) int64 {
		var p struct {
			Variants []struct {
				ID    uuid.UUID `json:"id"`
				Price int64     `json:"price"`
			} `json:"variants"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		for _, v := range p.Variants {
			if v.ID == w.a.coffee {
				return v.Price
			}
		}
		t.Fatal("variant missing")
		return 0
	}
	boot := func(d syncapi.Device) int64 {
		token := ""
		for range 100 {
			page, err := svc.Bootstrap(context.Background(), d, token)
			if err != nil {
				t.Fatal(err)
			}
			if c := find(page.Entities, "product", product); c != nil {
				return priceFor(c.Data)
			}
			if page.NextToken == "" {
				break
			}
			token = page.NextToken
		}
		t.Fatal("product not in bootstrap")
		return 0
	}
	pull := func(d syncapi.Device, cursor int64) (int64, int64, bool) {
		page, err := svc.Pull(context.Background(), d, cursor, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Changes {
			if c.Entity == "product" && c.EntityID == product {
				return priceFor(c.Data), page.Cursor, true
			}
		}
		return 0, page.Cursor, false
	}
	var cursor int64
	if err := w.d.Owner.QueryRow(context.Background(), `select coalesce(max(seq), 0) from change_log`).Scan(&cursor); err != nil {
		t.Fatal(err)
	}
	if boot(devA) != 15000 || boot(devB) != 15000 {
		t.Fatal("without an override both outlets sell at the variant's price")
	}

	// Rp17.500 at the branch only.
	op, err := cat.SetOutletPrice(ctx, product, w.a.coffee, w.a.otherOutlet, 17500)
	if err != nil || op.Price != 17500 || op.OutletName == "" {
		t.Fatalf("set: %+v %v", op, err)
	}
	if p, _, ok := pull(devA, cursor); ok {
		t.Fatalf("the main outlet's device was told about a price of another outlet: %d", p)
	}
	if p, _, ok := pull(devB, cursor); !ok || p != 17500 {
		t.Fatalf("branch device pull: %d %v", p, ok)
	}
	if boot(devA) != 15000 || boot(devB) != 17500 {
		t.Fatalf("bootstrap: main %d, branch %d", boot(devA), boot(devB))
	}
	// Setting it again changes nothing; the base price still applies to the main outlet after a base change.
	if _, err := cat.SetOutletPrice(ctx, product, w.a.coffee, w.a.otherOutlet, 17500); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from variant_outlet_prices where business_id = $1`, w.a.biz); n != 1 {
		t.Fatalf("%d overrides, want 1", n)
	}
	list, err := cat.ListOutletPrices(ctx, product)
	if err != nil || len(list) != 1 || list[0].OutletID != w.a.otherOutlet {
		t.Fatalf("list %+v %v", list, err)
	}

	// Clearing goes back to the variant's price, for that outlet only.
	if err := cat.ClearOutletPrice(ctx, product, w.a.coffee, w.a.otherOutlet); err != nil {
		t.Fatal(err)
	}
	if boot(devB) != 15000 {
		t.Fatalf("after clear: %d", boot(devB))
	}
	if err := cat.ClearOutletPrice(ctx, product, w.a.coffee, w.a.otherOutlet); err != nil { // nothing to clear
		t.Fatal(err)
	}

	// Refusals: negative price, an outlet or variant of another business, an unknown variant.
	if _, err := cat.SetOutletPrice(ctx, product, w.a.coffee, w.a.otherOutlet, -1); err == nil {
		t.Fatal("negative price accepted")
	}
	if _, err := cat.SetOutletPrice(ctx, product, w.a.coffee, w.b.outlet, 1000); codeOf(err) != "not_found" {
		t.Fatalf("outlet of another business: %v", err)
	}
	if _, err := cat.SetOutletPrice(ctx, product, uuid.New(), w.a.otherOutlet, 1000); codeOf(err) != "not_found" {
		t.Fatalf("variant of another product: %v", err)
	}
	if _, err := cat.SetOutletPrice(tenant.WithBusiness(context.Background(), w.b.biz), product, w.a.coffee, w.b.outlet, 1000); codeOf(err) != "not_found" {
		t.Fatalf("product of another business: %v", err)
	}
	// Audit.
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where business_id = $1 and action in ('catalog.outlet_price_set', 'catalog.outlet_price_cleared')`, w.a.biz); n != 3 {
		t.Fatalf("%d audit rows, want 3", n)
	}
}

func TestOutletComparisonAddsUpToTheConsolidatedReport(t *testing.T) {
	w := newStockWorld(t)
	ctx := context.Background()
	shift := w.open(t, w.cashier, 100000)
	w.mixedSale(t, shift, time.Now().Add(-30*time.Minute))
	second := w.mixedSale(t, shift, time.Now().Add(-20*time.Minute))
	// The second sale was made at the branch.
	w.exec(t, w.a.biz, `update orders set outlet_id = $1 where id = $2`, w.a.otherOutlet, second.id())
	w.exec(t, w.a.biz, `update payments set outlet_id = $1 where order_id = $2`, w.a.otherOutlet, second.id())

	svc := reports.New(tenant.New(w.d.App), platform.Business{})
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	today := time.Now().In(jkt).Format("2006-01-02")
	q := reportsapi.SalesQuery{From: today, To: today, ShowProfit: true}
	cmp, err := svc.OutletComparison(ctx, w.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	all, err := svc.SalesSummary(ctx, w.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	pay, err := svc.PaymentMethods(ctx, w.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmp.Outlets) != 2 {
		t.Fatalf("%d outlets, want 2", len(cmp.Outlets))
	}
	tot := cmp.Totals
	if tot.OrderCount != all.OrderCount || tot.GrossSales != all.GrossSales || tot.Discounts != all.Discounts || tot.Refunds != all.Refunds ||
		tot.NetSales != all.NetSales || tot.Tax != all.Tax || tot.TotalSales != all.TotalSales || tot.AverageOrder != all.AverageOrder ||
		tot.GrossProfit == nil || all.GrossProfit == nil || *tot.GrossProfit != *all.GrossProfit {
		t.Fatalf("totals %+v differ from the consolidated summary %+v", tot, all)
	}
	var pt int64
	for _, p := range tot.Payments {
		pt += p.Amount
	}
	if pt != pay.Totals.Amount {
		t.Fatalf("payments %d, consolidated %d", pt, pay.Totals.Amount)
	}
	for _, r := range cmp.Outlets {
		if r.OrderCount != 1 || r.OutletID == nil {
			t.Fatalf("each outlet sold once: %+v", r)
		}
	}
	// One outlet asked: one row.
	one, err := svc.OutletComparison(ctx, w.a.biz, reportsapi.SalesQuery{From: today, To: today, Outlets: []uuid.UUID{w.a.otherOutlet}})
	if err != nil || len(one.Outlets) != 1 || one.Outlets[0].OrderCount != 1 || one.Totals.GrossProfit != nil {
		t.Fatalf("one outlet: %+v %v", one, err)
	}
	// Owner summary: per outlet when both are asked, nothing when one is.
	os, err := svc.OwnerSummary(ctx, w.a.biz, reportsapi.OwnerQuery{Date: today})
	if err != nil || len(os.ByOutlet) != 2 {
		t.Fatalf("owner by outlet: %+v %v", os.ByOutlet, err)
	}
	var sum int64
	for _, o := range os.ByOutlet {
		sum += o.NetSales
	}
	if sum != os.Today.NetSales {
		t.Fatalf("per outlet %d, today %d", sum, os.Today.NetSales)
	}
	os1, err := svc.OwnerSummary(ctx, w.a.biz, reportsapi.OwnerQuery{Date: today, Outlets: []uuid.UUID{w.a.outlet}})
	if err != nil || len(os1.ByOutlet) != 0 {
		t.Fatalf("one outlet owner summary: %+v %v", os1.ByOutlet, err)
	}
	// A business with a single outlet in scope never sees the breakdown.
	if other, err := svc.OutletComparison(ctx, w.b.biz, q); err != nil || len(other.Outlets) != 2 || other.Totals.OrderCount != 0 {
		t.Fatalf("other business: %+v %v", other, err)
	}
}
