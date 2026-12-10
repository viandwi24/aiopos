//go:build integration

package main

// PAR-13 (docs/specs/modules/inventory-purchasing.md): returns to a supplier, credit notes, the moving average cost,
// supplier import and export, the purchasing report, and isolation between businesses as pos_app. Real Postgres.

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/tenant"
)

func (w *purchasingWorld) setMethod(t *testing.T, method string) {
	t.Helper()
	if _, err := w.svc.SetSettings(context.Background(), w.a.biz, api.Settings{CostMethod: method}, api.Actor{}); err != nil {
		t.Fatal(err)
	}
}

func (w *purchasingWorld) coffeeCost(t *testing.T) int {
	t.Helper()
	return w.count(t, w.a.biz, `select cost from product_variants where business_id = $1 and id = $2`, w.a.biz, w.a.coffee)
}

func (w *purchasingWorld) coffeeOnHand(t *testing.T) string {
	t.Helper()
	return w.str(t, w.a.biz, `select coalesce(sum(on_hand), 0)::text from stock_balances where business_id = $1 and variant_id = $2`, w.a.biz, w.a.coffee)
}

// received makes a placed order of one coffee line and receives all of it at the given unit cost: the bill is
// qty x cost. It answers the order and the bill id.
func (w *purchasingWorld) received(t *testing.T, qty string, cost int64) (api.Order, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	o, err := w.svc.CreateOrder(ctx, w.a.biz, api.OrderInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet,
		Lines: []api.LineInput{{Kind: api.KindVariant, ItemID: w.a.coffee, Qty: qty, UnitCost: cost}}}, nil, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if o, err = w.svc.PlaceOrder(ctx, w.a.biz, o.ID, nil); err != nil {
		t.Fatal(err)
	}
	o, err = w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: o.Lines[0].ID, Qty: qty}}})
	if err != nil {
		t.Fatal(err)
	}
	return o, o.Receipts[0].BillID.UUID
}

func (w *purchasingWorld) sendBack(t *testing.T, qty string, cost int64, settlement string) api.Return {
	t.Helper()
	ctx := context.Background()
	r, err := w.svc.CreateReturn(ctx, w.a.biz, api.ReturnInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet,
		Lines: []api.ReturnLineInput{{VariantID: w.a.coffee, Qty: qty, UnitCost: &cost}}}, nil, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if r, err = w.svc.SendReturn(ctx, w.a.biz, r.ID, settlement, nil, api.Actor{}); err != nil {
		t.Fatalf("send return: %v", err)
	}
	return r
}

func TestPurchasingReturnLowersStockAndDebt(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	_, bill := w.received(t, "10", 5000) // 50.000 owed, 10 on hand

	// A draft touches nothing; the unit cost defaults to the last purchase price from this supplier.
	draft, err := w.svc.CreateReturn(ctx, w.a.biz, api.ReturnInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet, Note: "Rusak",
		Lines: []api.ReturnLineInput{{VariantID: w.a.coffee, Qty: "5"}}}, nil, api.Actor{})
	if err != nil || draft.Number != "PR-00001" || draft.Status != api.ReturnDraft || draft.Total != 25000 || draft.Lines[0].UnitCost != 5000 {
		t.Fatalf("draft %+v %v", draft, err)
	}
	if got := w.coffeeOnHand(t); got != "10.000" {
		t.Fatalf("a draft moved stock: %s", got)
	}
	// The same id again answers the stored draft.
	if again, err := w.svc.CreateReturn(ctx, w.a.biz, api.ReturnInput{ID: draft.ID, SupplierID: w.sup, OutletID: w.a.outlet}, nil, api.Actor{}); err != nil || again.Number != draft.Number {
		t.Fatalf("resend create %+v %v", again, err)
	}
	// An empty draft cannot leave; a draft can be replaced.
	empty, _ := w.svc.CreateReturn(ctx, w.a.biz, api.ReturnInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet}, nil, api.Actor{})
	if _, err := w.svc.SendReturn(ctx, w.a.biz, empty.ID, api.SettleBill, nil, api.Actor{}); !isCode(err, "return_empty") {
		t.Fatalf("empty return: %v", err)
	}

	// More than is on the shelf is refused and writes nothing.
	tooMany, _ := w.svc.SetReturn(ctx, w.a.biz, empty.ID, api.ReturnInput{SupplierID: w.sup, OutletID: w.a.outlet,
		Lines: []api.ReturnLineInput{{VariantID: w.a.coffee, Qty: "10.5"}}}, nil)
	if _, err := w.svc.SendReturn(ctx, w.a.biz, tooMany.ID, api.SettleBill, nil, api.Actor{}); !isCode(err, "insufficient_stock") {
		t.Fatalf("return more than on hand: %v", err)
	}
	if got := w.coffeeOnHand(t); got != "10.000" || w.count(t, w.a.biz, `select count(*) from stock_movements where business_id = $1 and reason = 'purchase_return'`, w.a.biz) != 0 {
		t.Fatalf("refused return wrote something: %s", got)
	}

	// Sending 5 takes 5 off the shelf and 25.000 off the debt, as a credit payment (not cash).
	sent, err := w.svc.SendReturn(ctx, w.a.biz, draft.ID, api.SettleBill, nil, api.Actor{})
	if err != nil || sent.Status != api.ReturnSent || sent.Settlement != api.SettleBill || sent.SentAt == nil || !sent.CreditID.Valid || sent.CreditAmount != 25000 || sent.CreditUsed != 25000 {
		t.Fatalf("sent %+v %v", sent, err)
	}
	if got := w.coffeeOnHand(t); got != "5.000" {
		t.Fatalf("stock after the return: %s", got)
	}
	b, err := w.svc.Bill(ctx, w.a.biz, bill, nil)
	if err != nil || b.Paid != 25000 || b.Balance != 25000 || len(b.Payments) != 1 || b.Payments[0].Method != api.MethodCredit {
		t.Fatalf("bill %+v %v", b, err)
	}
	w.stockMatches(t)
	if n := w.count(t, w.a.biz, `select count(*) from stock_movements where business_id = $1 and reason = 'purchase_return' and qty_delta = -5 and ref_type = 'purchase_return' and ref_id = $2`, w.a.biz, draft.ID); n != 1 {
		t.Fatalf("%d return movements", n)
	}
	// It left a trace in the audit log and the event for the books.
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where business_id = $1 and action = 'purchasing.return_sent' and target_id = $2`, w.a.biz, draft.ID); n != 1 {
		t.Fatalf("%d audit rows", n)
	}
	if n := w.count(t, w.a.biz, `select count(*) from outbox_events where business_id = $1 and type = 'purchase_return.sent'`, w.a.biz); n != 1 {
		t.Fatalf("%d return events", n)
	}
	// A credit payment is not a supplier payment event (it is not cash).
	if n := w.count(t, w.a.biz, `select count(*) from outbox_events where business_id = $1 and type = 'supplier_payment.created'`, w.a.biz); n != 0 {
		t.Fatalf("%d supplier payment events for a credit", n)
	}

	// Sending again changes nothing; a sent return cannot be replaced or cancelled.
	if again, err := w.svc.SendReturn(ctx, w.a.biz, draft.ID, api.SettleCredit, nil, api.Actor{}); err != nil || again.Settlement != api.SettleBill {
		t.Fatalf("resend %+v %v", again, err)
	}
	if got := w.coffeeOnHand(t); got != "5.000" {
		t.Fatalf("resend moved stock: %s", got)
	}
	if _, err := w.svc.SetReturn(ctx, w.a.biz, draft.ID, api.ReturnInput{SupplierID: w.sup, OutletID: w.a.outlet}, nil); !isCode(err, "return_not_draft") {
		t.Fatalf("replace a sent return: %v", err)
	}
	if _, err := w.svc.CancelReturn(ctx, w.a.biz, draft.ID, nil, api.Actor{}); !isCode(err, "return_not_draft") {
		t.Fatalf("cancel a sent return: %v", err)
	}
	// A draft cancels, and then cannot be sent. Nothing is deleted.
	if c, err := w.svc.CancelReturn(ctx, w.a.biz, tooMany.ID, nil, api.Actor{}); err != nil || c.Status != api.ReturnCancelled {
		t.Fatalf("cancel %+v %v", c, err)
	}
	if _, err := w.svc.SendReturn(ctx, w.a.biz, tooMany.ID, api.SettleBill, nil, api.Actor{}); !isCode(err, "return_not_draft") {
		t.Fatalf("send a cancelled return: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchase_returns where business_id = $1`, w.a.biz); n != 2 {
		t.Fatalf("%d returns kept", n)
	}
	// The ledger never loses a row: a return row cannot be deleted.
	err = tenant.New(w.d.App).Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from purchase_returns where business_id = $1`, w.a.biz)
		return err
	})
	if err == nil {
		t.Fatal("deleted a return")
	}
}

func TestPurchasingCreditNoteAndLeftover(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	_, bill := w.received(t, "10", 5000) // 50.000 owed

	// Kept as a credit note: the bill is untouched until the note is spent.
	r := w.sendBack(t, "4", 5000, api.SettleCredit) // 20.000
	if r.CreditUsed != 0 || r.CreditAmount != 20000 {
		t.Fatalf("credit %+v", r)
	}
	if b, _ := w.svc.Bill(ctx, w.a.biz, bill, nil); b.Paid != 0 {
		t.Fatalf("a kept credit paid the bill: %+v", b)
	}
	credits, err := w.svc.Credits(ctx, w.a.biz, api.CreditFilter{OnlyOpen: true})
	if err != nil || len(credits) != 1 || credits[0].Number != "NK-00001" || credits[0].Balance != 20000 || credits[0].SupplierID != w.sup {
		t.Fatalf("credits %+v %v", credits, err)
	}

	// Spend 15.000 on the bill; more than the note holds is refused; a resent id writes once.
	use := uuid.New()
	b, err := w.svc.ApplyCredit(ctx, w.a.biz, bill, api.CreditUseInput{ID: use, CreditID: credits[0].ID, Amount: 15000}, nil, api.Actor{})
	if err != nil || b.Paid != 15000 || b.Balance != 35000 {
		t.Fatalf("apply %+v %v", b, err)
	}
	if b, err = w.svc.ApplyCredit(ctx, w.a.biz, bill, api.CreditUseInput{ID: use, CreditID: credits[0].ID, Amount: 15000}, nil, api.Actor{}); err != nil || b.Paid != 15000 {
		t.Fatalf("resend apply %+v %v", b, err)
	}
	if _, err := w.svc.ApplyCredit(ctx, w.a.biz, bill, api.CreditUseInput{ID: uuid.New(), CreditID: credits[0].ID, Amount: 5001}, nil, api.Actor{}); !isCode(err, "credit_exceeds_balance") {
		t.Fatalf("spend more than the note holds: %v", err)
	}
	if _, err := w.svc.ApplyCredit(ctx, w.a.biz, bill, api.CreditUseInput{ID: use, CreditID: credits[0].ID, Amount: 1}, nil, api.Actor{}); !isCode(err, "payment_id_taken") {
		t.Fatalf("reuse a use id for another amount: %v", err)
	}
	if left, _ := w.svc.Credits(ctx, w.a.biz, api.CreditFilter{OnlyOpen: true}); len(left) != 1 || left[0].Balance != 5000 {
		t.Fatalf("credit left %+v", left)
	}
	// A real payment still works next to it, and the bill never goes below zero.
	if _, err := w.svc.Pay(ctx, w.a.biz, bill, api.PaymentInput{ID: uuid.New(), Amount: 35000, Method: "cash"}, nil, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.ApplyCredit(ctx, w.a.biz, bill, api.CreditUseInput{ID: uuid.New(), CreditID: credits[0].ID, Amount: 1}, nil, api.Actor{}); !isCode(err, "payment_exceeds_balance") {
		t.Fatalf("spend on a paid bill: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from supplier_bills where business_id = $1 and paid > amount`, w.a.biz); n != 0 {
		t.Fatal("a bill is paid beyond its amount")
	}

	// A return worth more than the open bills: the bills are settled and the rest stays a credit note.
	_, bill2 := w.received(t, "2", 5000) // 10.000 owed, 8 + 2 on hand
	big := w.sendBack(t, "3", 5000, api.SettleBill)
	if big.CreditAmount != 15000 || big.CreditUsed != 10000 {
		t.Fatalf("leftover %+v", big)
	}
	if b2, _ := w.svc.Bill(ctx, w.a.biz, bill2, nil); b2.Balance != 0 || b2.Status != api.BillsPaid {
		t.Fatalf("bill 2 %+v", b2)
	}
	if left, _ := w.svc.Credits(ctx, w.a.biz, api.CreditFilter{OnlyOpen: true}); len(left) != 2 {
		t.Fatalf("open credits %+v", left)
	}
	if n := w.count(t, w.a.biz, `select count(*) from supplier_credits where business_id = $1 and used > amount`, w.a.biz); n != 0 {
		t.Fatal("a credit note is used beyond its amount")
	}
}

func TestPurchasingMovingAverageOverThreeReceipts(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	w.setMethod(t, api.CostAverage)
	if s, err := w.svc.Settings(ctx, w.a.biz); err != nil || s.CostMethod != api.CostAverage {
		t.Fatalf("settings %+v %v", s, err)
	}
	if w.coffeeCost(t) != 6000 {
		t.Fatalf("seed cost %d", w.coffeeCost(t))
	}
	avg := func() int {
		return w.count(t, w.a.biz, `select average_cost from purchasing_variant_costs where business_id = $1 and variant_id = $2`, w.a.biz, w.a.coffee)
	}

	// 1. Nothing on the shelf: the cost becomes the price of the receipt (10 at 5.000).
	w.received(t, "10", 5000)
	if w.coffeeCost(t) != 5000 || avg() != 5000 {
		t.Fatalf("after 1: cost %d average %d", w.coffeeCost(t), avg())
	}
	// 2. 10 at 5.000 on hand, 10 more at 6.000: 5.500.
	w.received(t, "10", 6000)
	if w.coffeeCost(t) != 5500 || avg() != 5500 {
		t.Fatalf("after 2: cost %d average %d", w.coffeeCost(t), avg())
	}
	// A return does not move the average (it leaves at the average cost).
	w.sendBack(t, "5", 5500, api.SettleCredit)
	if w.coffeeCost(t) != 5500 {
		t.Fatalf("a return moved the cost to %d", w.coffeeCost(t))
	}
	// 3. 15 on hand at 5.500, 5 more at 7.000: (15 x 5.500 + 5 x 7.000) / 20 = 5.875.
	w.received(t, "5", 7000)
	if w.coffeeCost(t) != 5875 || avg() != 5875 {
		t.Fatalf("after 3: cost %d average %d", w.coffeeCost(t), avg())
	}
	// 4. Rounding half up: 20 at 5.875 on hand, 1.5 at 6.000 -> 5.875 + 125 x 1.5 / 21.5 = 5883.72 -> 5.884.
	w.received(t, "1.5", 6000)
	if w.coffeeCost(t) != 5884 {
		t.Fatalf("after 4: cost %d", w.coffeeCost(t))
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchase_receipts where business_id = $1 and cost_updated`, w.a.biz); n != 4 {
		t.Fatalf("%d receipts flagged cost_updated", n)
	}

	// Switching back to the last price rewrites nothing: the cost stays, the stored average stays, and the next
	// receipt follows the new rule (only on request).
	w.setMethod(t, api.CostLast)
	if w.coffeeCost(t) != 5884 || avg() != 5884 {
		t.Fatalf("switch rewrote history: cost %d average %d", w.coffeeCost(t), avg())
	}
	w.received(t, "1", 9000)
	if w.coffeeCost(t) != 5884 || avg() != 5884 {
		t.Fatalf("a last-price receipt without the box moved the cost: %d / %d", w.coffeeCost(t), avg())
	}
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where business_id = $1 and action = 'purchasing.cost_method_changed'`, w.a.biz); n != 2 {
		t.Fatalf("%d method changes audited", n)
	}
	if _, err := w.svc.SetSettings(ctx, w.a.biz, api.Settings{CostMethod: "fifo"}, api.Actor{}); !isCode(err, "invalid_settings") {
		t.Fatalf("fifo: %v", err)
	}
}

func TestPurchasingLastPriceMethodIsTheDefaultAndUnchanged(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	if s, err := w.svc.Settings(ctx, w.a.biz); err != nil || s.CostMethod != api.CostLast {
		t.Fatalf("default %+v %v", s, err)
	}
	o := w.ordered(t, false)
	coffee := lineOf(o, api.KindVariant, w.a.coffee)
	// Without the box the cost stays; with it the cost is the price of the receipt; no average is kept.
	if _, err := w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: coffee.ID, Qty: "2"}}}); err != nil || w.coffeeCost(t) != 6000 {
		t.Fatalf("no box: %d %v", w.coffeeCost(t), err)
	}
	if _, err := w.receive(t, o, uuid.New(), api.ReceiveInput{UpdateCost: true, Lines: []api.ReceiveLine{{OrderLineID: coffee.ID, Qty: "2", UnitCost: ptr(int64(7000))}}}); err != nil || w.coffeeCost(t) != 7000 {
		t.Fatalf("box: %d %v", w.coffeeCost(t), err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchasing_variant_costs where business_id = $1`, w.a.biz); n != 0 {
		t.Fatalf("%d averages kept under the last-price method", n)
	}
}

func TestPurchasingSupplierImportExport(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	csv := "nama,kontak,telepon,alamat,catatan,tempo bayar (hari)\n" +
		"PT Gula Manis,Bu Rina,0812,Jl. Gula 1,Kirim Senin,7\n" +
		"cv kopi jaya,,,,,\n" + // exists already (any case)
		"Toko Susu,,,,,\n"
	// A dry run writes nothing.
	dry, err := w.svc.ImportSuppliers(ctx, w.a.biz, api.ImportRequest{FileName: "s.csv", Data: []byte(csv), DryRun: true}, api.Actor{})
	if err != nil || dry.Created != 2 || dry.Skipped != 1 || dry.Committed || w.count(t, w.a.biz, `select count(*) from purchase_suppliers where business_id = $1`, w.a.biz) != 1 {
		t.Fatalf("dry run %+v %v", dry, err)
	}
	res, err := w.svc.ImportSuppliers(ctx, w.a.biz, api.ImportRequest{FileName: "s.csv", Data: []byte(csv)}, api.Actor{})
	if err != nil || !res.Committed || res.Created != 2 || res.Skipped != 1 || len(res.Errors) != 0 {
		t.Fatalf("import %+v %v", res, err)
	}
	if n := w.count(t, w.a.biz, `select term_days from purchase_suppliers where business_id = $1 and name = 'PT Gula Manis'`, w.a.biz); n != 7 {
		t.Fatalf("term %d", n)
	}
	// The same file again changes nothing.
	again, err := w.svc.ImportSuppliers(ctx, w.a.biz, api.ImportRequest{FileName: "s.csv", Data: []byte(csv)}, api.Actor{})
	if err != nil || again.Created != 0 || again.Skipped != 3 || again.Committed || w.count(t, w.a.biz, `select count(*) from purchase_suppliers where business_id = $1`, w.a.biz) != 3 {
		t.Fatalf("second import %+v %v", again, err)
	}
	// Update mode applies the cells that are filled, and only those.
	upd := "nama,telepon,tempo bayar (hari)\nCV Kopi Jaya,0899,30\n"
	u, err := w.svc.ImportSuppliers(ctx, w.a.biz, api.ImportRequest{Data: []byte(upd), OnExisting: api.ImportExistingUpdate}, api.Actor{})
	if err != nil || u.Updated != 1 || !u.Committed {
		t.Fatalf("update %+v %v", u, err)
	}
	if ph := w.str(t, w.a.biz, `select phone from purchase_suppliers where id = $1`, w.sup); ph != "0899" {
		t.Fatalf("phone %s", ph)
	}
	if n := w.count(t, w.a.biz, `select term_days from purchase_suppliers where id = $1`, w.sup); n != 30 {
		t.Fatalf("term %d", n)
	}

	// One bad row cancels everything in all_or_nothing and only itself in valid_only.
	bad := "nama,tempo bayar (hari)\nSupplier Baru,5\n,3\nSupplier Dobel,400\nsupplier baru,1\n"
	r1, err := w.svc.ImportSuppliers(ctx, w.a.biz, api.ImportRequest{Data: []byte(bad)}, api.Actor{})
	if err != nil || r1.Committed || len(r1.Errors) != 3 || w.count(t, w.a.biz, `select count(*) from purchase_suppliers where business_id = $1`, w.a.biz) != 3 {
		t.Fatalf("all or nothing %+v %v", r1, err)
	}
	cols := map[string]bool{}
	for _, e := range r1.Errors {
		cols[e.Code] = true
	}
	if !cols["required"] || !cols["invalid_number"] || !cols["duplicate_in_file"] {
		t.Fatalf("error codes %+v", r1.Errors)
	}
	r2, err := w.svc.ImportSuppliers(ctx, w.a.biz, api.ImportRequest{Data: []byte(bad), Mode: api.ImportModeValidOnly}, api.Actor{})
	if err != nil || !r2.Committed || r2.Created != 1 || w.count(t, w.a.biz, `select count(*) from purchase_suppliers where business_id = $1`, w.a.biz) != 4 {
		t.Fatalf("valid only %+v %v", r2, err)
	}
	if _, err := w.svc.ImportSuppliers(ctx, w.a.biz, api.ImportRequest{Data: []byte("alamat\nx\n")}, api.Actor{}); !isCode(err, "import_file_invalid") {
		t.Fatalf("no name column: %v", err)
	}

	// The export carries the template columns first, so it can be imported back; owed money is added.
	_, _ = w.received(t, "2", 5000)
	f, err := w.svc.ExportSuppliers(ctx, w.a.biz, "csv", false, api.Actor{})
	if err != nil || !strings.HasSuffix(f.FileName, ".csv") {
		t.Fatalf("export %+v %v", f, err)
	}
	body := string(f.Data)
	if !strings.Contains(body, "nama,kontak,telepon,alamat,catatan,tempo bayar (hari),hutang berjalan,lewat jatuh tempo,status") || !strings.Contains(body, "CV Kopi Jaya") || !strings.Contains(body, "10000") {
		t.Fatalf("export body:\n%s", body)
	}
	back, err := w.svc.ImportSuppliers(ctx, w.a.biz, api.ImportRequest{Data: f.Data, DryRun: true}, api.Actor{})
	if err != nil || back.Created != 0 || back.Skipped != 4 || len(back.Errors) != 0 {
		t.Fatalf("re-import of the export %+v %v", back, err)
	}
	x, err := w.svc.ExportSuppliers(ctx, w.a.biz, "xlsx", true, api.Actor{})
	if err != nil || !bytes.HasPrefix(x.Data, []byte("PK")) {
		t.Fatalf("xlsx export: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where business_id = $1 and action in ('purchasing.suppliers_exported', 'purchasing.suppliers_imported')`, w.a.biz); n < 4 {
		t.Fatalf("%d import/export audit rows", n)
	}
	for _, format := range []string{"xlsx", "csv"} {
		tpl, err := w.svc.ImportTemplate(format)
		if err != nil || len(tpl.Data) == 0 {
			t.Fatalf("template %s: %v", format, err)
		}
		if ok, err := w.svc.ImportSuppliers(ctx, w.a.biz, api.ImportRequest{Data: tpl.Data, DryRun: true}, api.Actor{}); err != nil || ok.TotalRows != 1 || len(ok.Errors) != 0 {
			t.Fatalf("template %s imports: %+v %v", format, ok, err)
		}
	}
}

func TestPurchasingReportMatchesTheLists(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	other := uuid.New()
	if _, err := w.svc.CreateSupplier(ctx, w.a.biz, api.NewSupplier{ID: other, Name: "UD Teh"}); err != nil {
		t.Fatal(err)
	}
	// Two receipts from the first supplier (50.000 and 12.500), one from the second (37.499), and a return of 20.000.
	w.received(t, "10", 5000)
	w.received(t, "2.5", 5000)
	o, err := w.svc.CreateOrder(ctx, w.a.biz, api.OrderInput{ID: uuid.New(), SupplierID: other, OutletID: w.a.outlet,
		Lines: []api.LineInput{{Kind: api.KindVariant, ItemID: w.a.tea, Qty: "4.5", UnitCost: 8333}}}, nil, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if o, err = w.svc.PlaceOrder(ctx, w.a.biz, o.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: o.Lines[0].ID, Qty: "4.5"}}}); err != nil {
		t.Fatal(err)
	}
	w.sendBack(t, "4", 5000, api.SettleCredit)

	rep, err := w.svc.Report(ctx, w.a.biz, api.ReportQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.GroupBy != api.GroupSupplier || rep.Receipts != 3 || rep.Purchased != 62500+37499 || rep.Returns != 1 || rep.Returned != 20000 || rep.Net != 62500+37499-20000 {
		t.Fatalf("report %+v", rep)
	}
	if len(rep.Rows) != 2 || rep.Rows[0].SupplierID == nil || *rep.Rows[0].SupplierID != w.sup || rep.Rows[0].Purchased != 62500 || rep.Rows[0].Net != 42500 || *rep.Rows[0].Owed != 62500 {
		t.Fatalf("rows %+v", rep.Rows)
	}
	// It matches the purchase list: the total of the received orders equals the report's purchases.
	orders, err := w.svc.Orders(ctx, w.a.biz, api.OrderFilter{Status: api.StatusReceived})
	if err != nil {
		t.Fatal(err)
	}
	var listed int64
	for _, x := range orders {
		listed += x.Total
	}
	if listed != rep.Purchased {
		t.Fatalf("list total %d, report %d", listed, rep.Purchased)
	}
	// One supplier, by day and by month.
	one, err := w.svc.Report(ctx, w.a.biz, api.ReportQuery{SupplierID: &other})
	if err != nil || one.Purchased != 37499 || one.Returned != 0 || len(one.Rows) != 1 {
		t.Fatalf("one supplier %+v %v", one, err)
	}
	day, err := w.svc.Report(ctx, w.a.biz, api.ReportQuery{GroupBy: api.GroupDay})
	if err != nil || len(day.Rows) != 1 || day.Rows[0].Purchased != rep.Purchased || day.Rows[0].Returned != 20000 || day.Rows[0].Receipts != 3 {
		t.Fatalf("by day %+v %v", day, err)
	}
	month, err := w.svc.Report(ctx, w.a.biz, api.ReportQuery{GroupBy: api.GroupMonth})
	if err != nil || len(month.Rows) != 1 || len(month.Rows[0].Key) != 7 || month.Net != rep.Net {
		t.Fatalf("by month %+v %v", month, err)
	}
	// A period without activity is empty; a bad range or grouping is refused.
	old := time.Now().AddDate(-1, 0, 0)
	if none, err := w.svc.Report(ctx, w.a.biz, api.ReportQuery{From: old, To: old.AddDate(0, 0, 10)}); err != nil || len(none.Rows) != 0 || none.Net != 0 {
		t.Fatalf("empty period %+v %v", none, err)
	}
	if _, err := w.svc.Report(ctx, w.a.biz, api.ReportQuery{From: time.Now(), To: time.Now().AddDate(0, 0, -2)}); !isCode(err, "invalid_report") {
		t.Fatalf("reversed range: %v", err)
	}
	if _, err := w.svc.Report(ctx, w.a.biz, api.ReportQuery{From: old.AddDate(-2, 0, 0), To: time.Now()}); !isCode(err, "invalid_report") {
		t.Fatalf("range over a year: %v", err)
	}
	if _, err := w.svc.Report(ctx, w.a.biz, api.ReportQuery{GroupBy: "weekly"}); !isCode(err, "invalid_report") {
		t.Fatalf("grouping: %v", err)
	}
	// Outside the outlet scope nothing shows.
	if out, err := w.svc.Report(ctx, w.a.biz, api.ReportQuery{Outlets: []uuid.UUID{w.a.otherOutlet}}); err != nil || out.Purchased != 0 || out.Returned != 0 {
		t.Fatalf("outside the scope %+v %v", out, err)
	}
	f, err := w.svc.ExportReport(ctx, w.a.biz, api.ReportQuery{}, "csv")
	if err != nil || !strings.Contains(string(f.Data), "supplier,penerimaan,pembelian,retur,nilai retur,bersih,hutang berjalan") || !strings.Contains(string(f.Data), "Jumlah,3,99999,1,20000,79999") {
		t.Fatalf("export %v:\n%s", err, f.Data)
	}
	if x, err := w.svc.ExportReport(ctx, w.a.biz, api.ReportQuery{GroupBy: api.GroupDay}, "xlsx"); err != nil || !bytes.HasPrefix(x.Data, []byte("PK")) {
		t.Fatalf("xlsx report: %v", err)
	}
}

func TestPurchasingReturnsAreScopedAndIsolated(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	w.received(t, "10", 5000)
	r := w.sendBack(t, "2", 5000, api.SettleCredit)
	elsewhere := []uuid.UUID{w.a.otherOutlet}
	if _, err := w.svc.Return(ctx, w.a.biz, r.ID, elsewhere); !isCode(err, "not_found") {
		t.Fatalf("return outside the scope: %v", err)
	}
	if list, err := w.svc.Returns(ctx, w.a.biz, api.ReturnFilter{Outlets: elsewhere}); err != nil || len(list) != 0 {
		t.Fatalf("list outside the scope: %v %v", list, err)
	}
	if list, err := w.svc.Credits(ctx, w.a.biz, api.CreditFilter{Outlets: elsewhere}); err != nil || len(list) != 0 {
		t.Fatalf("credits outside the scope: %v %v", list, err)
	}
	if _, err := w.svc.CreateReturn(ctx, w.a.biz, api.ReturnInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet}, elsewhere, api.Actor{}); err == nil {
		t.Fatal("created a return in an outlet outside the scope")
	}
	if _, err := w.svc.SendReturn(ctx, w.a.biz, r.ID, api.SettleBill, elsewhere, api.Actor{}); !isCode(err, "not_found") {
		t.Fatalf("send outside the scope: %v", err)
	}

	// Business b sees none of it, cannot use a's return id, a's supplier or a's credit note.
	if list, err := w.svc.Returns(ctx, w.b.biz, api.ReturnFilter{}); err != nil || len(list) != 0 {
		t.Fatalf("b lists %v %v", list, err)
	}
	if _, err := w.svc.Return(ctx, w.b.biz, r.ID, nil); !isCode(err, "not_found") {
		t.Fatalf("b reads a's return: %v", err)
	}
	if _, err := w.svc.CreateReturn(ctx, w.b.biz, api.ReturnInput{ID: r.ID, SupplierID: w.sup, OutletID: w.b.outlet}, nil, api.Actor{}); !isCode(err, "invalid_return") {
		t.Fatalf("b takes a's return id (a's supplier is not b's): %v", err)
	}
	if _, err := w.svc.CreateReturn(ctx, w.b.biz, api.ReturnInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.b.outlet}, nil, api.Actor{}); !isCode(err, "invalid_return") {
		t.Fatalf("b returns to a's supplier: %v", err)
	}
	if s, err := w.svc.Settings(ctx, w.b.biz); err != nil || s.CostMethod != api.CostLast {
		t.Fatalf("b settings %+v %v", s, err)
	}
	// As pos_app with b's context, the new tables of a are empty to a raw query, and writes for a are refused.
	for _, table := range []string{"purchase_returns", "purchase_return_lines", "supplier_credits", "supplier_credit_uses", "purchasing_settings", "purchasing_variant_costs"} {
		var n int
		err := tenant.New(w.d.App).ReadTx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from `+table).Scan(&n)
		})
		if err != nil || n != 0 {
			t.Fatalf("%s as b: %d rows, %v", table, n, err)
		}
	}
	err := tenant.New(w.d.App).Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into purchasing_settings (business_id, cost_method) values ($1, 'average')`, w.a.biz)
		return err
	})
	if err == nil {
		t.Fatal("b wrote settings for a")
	}
	// A credit note's use cannot be edited or removed: the append-only trigger is on the table (a statement that
	// touches no row never fires a row trigger, so the catalog is asked instead).
	for _, trg := range []string{"supplier_credit_uses_append_only"} {
		var n int
		err := tenant.New(w.d.App).ReadTx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from pg_trigger where tgname = $1 and not tgisinternal`, trg).Scan(&n)
		})
		if err != nil || n != 1 {
			t.Fatalf("trigger %s: %d %v", trg, n, err)
		}
	}

	// Module off: the new calls answer 409 too.
	if _, err := w.svc.Report(ctx, w.b.biz, api.ReportQuery{}); err != nil {
		t.Fatalf("b report: %v", err)
	}
}

// A sent return is frozen by the database itself (migration 0067), not only by the service: no change to the header
// or the lines, as pos_app, whatever the code above does. A draft stays editable.
func TestPurchasingSentReturnIsFrozenByTrigger(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	w.received(t, "10", 5000)
	sent := w.sendBack(t, "2", 5000, api.SettleCredit)
	draft, err := w.svc.CreateReturn(ctx, w.a.biz, api.ReturnInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet,
		Lines: []api.ReturnLineInput{{VariantID: w.a.coffee, Qty: "1"}}}, nil, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	attempt := func(sql string, args ...any) error {
		return tenant.New(w.d.App).Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	p0001 := func(what string, err error) {
		t.Helper()
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "P0001" {
			t.Fatalf("%s: want P0001, got %v", what, err)
		}
	}
	p0001("change total", attempt(`update purchase_returns set total = 1 where business_id = $1 and id = $2`, w.a.biz, sent.ID))
	p0001("change note", attempt(`update purchase_returns set note = 'x' where business_id = $1 and id = $2`, w.a.biz, sent.ID))
	p0001("back to draft", attempt(`update purchase_returns set status = 'draft', sent_at = null, settlement = null where business_id = $1 and id = $2`, w.a.biz, sent.ID))
	p0001("change qty", attempt(`update purchase_return_lines set qty = 9, line_total = 45000 where business_id = $1 and return_id = $2`, w.a.biz, sent.ID))
	p0001("change price", attempt(`update purchase_return_lines set unit_cost = 1 where business_id = $1 and return_id = $2`, w.a.biz, sent.ID))
	p0001("delete a line", attempt(`delete from purchase_return_lines where business_id = $1 and return_id = $2`, w.a.biz, sent.ID))
	p0001("add a line", attempt(`insert into purchase_return_lines (id, business_id, return_id, position, variant_id, name, qty, unit_cost, line_total)
		values (gen_random_uuid(), $1, $2, 9, $3, 'x', 1, 1, 1)`, w.a.biz, sent.ID, w.a.coffee))
	// A draft is still editable, and the service refuses a sent return before it gets that far.
	if err := attempt(`update purchase_return_lines set qty = 2, line_total = 10000 where business_id = $1 and return_id = $2`, w.a.biz, draft.ID); err != nil {
		t.Fatalf("a draft line is frozen: %v", err)
	}
	if _, err := w.svc.SetReturn(ctx, w.a.biz, sent.ID, api.ReturnInput{SupplierID: w.sup, OutletID: w.a.outlet}, nil); !isCode(err, "return_not_draft") {
		t.Fatalf("service: %v", err)
	}
	got, err := w.svc.Return(ctx, w.a.biz, sent.ID, nil)
	if err != nil || got.Total != 10000 || got.Lines[0].Qty != "2" {
		t.Fatalf("sent return changed: %+v %v", got, err)
	}
}
