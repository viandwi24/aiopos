//go:build integration

package main

// MOD-07 (docs/specs/modules/inventory-purchasing.md): suppliers, purchase orders, goods receipts that
// write stock IN movements (and ingredients when fnb.recipes is on), hutang supplier (bills, payments),
// the events for accounting, the module switch and isolation between businesses as pos_app. Real Postgres.

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	coreplatform "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	"pos/api/internal/modules/purchasing"
	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/recipes"
	recipesapi "pos/api/internal/modules/recipes/api"
	"pos/api/internal/platform/tenant"
)

type purchasingWorld struct {
	*salesWorld
	found *foundation
	svc   *purchasing.Service
	sup   uuid.UUID // supplier of business a, term 14 days
	beans uuid.UUID // ingredient of business a (g)
}

func newPurchasingWorld(t *testing.T) *purchasingWorld {
	t.Helper()
	s := newSalesWorld(t)
	found, err := newFoundation(tenant.New(s.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	w := &purchasingWorld{salesWorld: s, found: found}
	w.svc = purchasing.NewService(tenant.New(s.d.App), found.Modules, coreplatform.Business{}, stock.Purchases{}, newRecipesIngredients(), nil)
	ctx := context.Background()
	// The coffee and the tea of business a keep stock.
	w.exec(t, w.a.biz, `update products set track_stock = true where business_id = $1`, w.a.biz)
	w.exec(t, w.b.biz, `update products set track_stock = true where business_id = $1`, w.b.biz)
	w.sup = uuid.New()
	if _, err := w.svc.CreateSupplier(ctx, w.a.biz, api.NewSupplier{ID: w.sup, Name: "CV Kopi Jaya", Phone: "0811", TermDays: 14}); err != nil {
		t.Fatal(err)
	}
	w.beans = uuid.New()
	rs := recipes.NewService(tenant.New(s.d.App), found.Modules, nil)
	if _, err := rs.CreateIngredient(ctx, w.a.biz, recipesapi.Actor{}, recipesapi.NewIngredient{ID: w.beans, Name: "Biji kopi", Unit: "g", CostPerK: 1000}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !t.Failed() {
			settle(t, found, s.d.Owner, s.a.biz, s.b.biz)
		}
	})
	return w
}

func (w *purchasingWorld) str(t *testing.T, biz uuid.UUID, q string, args ...any) (s string) {
	t.Helper()
	err := tenant.New(w.d.App).ReadTx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, q, args...).Scan(&s)
	})
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return s
}

// ordered makes a placed order of business a: coffee 10 at 5.000, tea 4.5 at 8.333, beans 1000 g at 2.
func (w *purchasingWorld) ordered(t *testing.T, withBeans bool) api.Order {
	t.Helper()
	ctx := context.Background()
	lines := []api.LineInput{
		{Kind: api.KindVariant, ItemID: w.a.coffee, Qty: "10", UnitCost: 5000},
		{Kind: api.KindVariant, ItemID: w.a.tea, Qty: "4.5", UnitCost: 8333},
	}
	if withBeans {
		lines = append(lines, api.LineInput{Kind: api.KindIngredient, ItemID: w.beans, Qty: "1000", UnitCost: 2})
	}
	o, err := w.svc.CreateOrder(ctx, w.a.biz, api.OrderInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet, Lines: lines}, nil, api.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if o, err = w.svc.PlaceOrder(ctx, w.a.biz, o.ID, nil); err != nil || o.Status != api.StatusOrdered {
		t.Fatalf("place: %v %v", o.Status, err)
	}
	return o
}

func lineOf(o api.Order, kind string, item uuid.UUID) api.OrderLine {
	for _, l := range o.Lines {
		if l.Kind == kind && l.ItemID == item {
			return l
		}
	}
	return api.OrderLine{}
}

func (w *purchasingWorld) receive(t *testing.T, o api.Order, id uuid.UUID, in api.ReceiveInput) (api.Order, error) {
	t.Helper()
	in.ReceiptID = id
	return w.svc.Receive(context.Background(), w.a.biz, o.ID, in, nil, api.Actor{})
}

// stockMatches checks that the balance of every variant of business a is the sum of its movements.
func (w *purchasingWorld) stockMatches(t *testing.T) {
	t.Helper()
	if n := w.count(t, w.a.biz, `select count(*) from stock_balances b where b.business_id = $1 and b.on_hand <>
		coalesce((select sum(qty_delta) from stock_movements m where m.business_id = b.business_id and m.outlet_id = b.outlet_id and m.variant_id = b.variant_id), 0)`, w.a.biz); n != 0 {
		t.Fatalf("%d variants whose balance is not the sum of their movements", n)
	}
}

func (w *purchasingWorld) stockOf(t *testing.T, variant uuid.UUID) string {
	t.Helper()
	return w.str(t, w.a.biz, `select coalesce(sum(qty_delta), 0)::text from stock_movements where business_id = $1 and variant_id = $2 and reason = 'purchase'`, w.a.biz, variant)
}

func TestPurchasingPartialReceivesFollowTheLedger(t *testing.T) {
	w := newPurchasingWorld(t)
	o := w.ordered(t, true)
	if o.Number != "PO-00001" || o.Total != 50000+37499+2000 { // 4.5 x 8.333 = 37498.5 -> 37499
		t.Fatalf("order %s total %d", o.Number, o.Total)
	}
	coffee, tea, beans := lineOf(o, api.KindVariant, w.a.coffee), lineOf(o, api.KindVariant, w.a.tea), lineOf(o, api.KindIngredient, w.beans)

	// First delivery: 6 coffee and 2.5 tea. Nothing of the beans yet.
	o1, err := w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{
		{OrderLineID: coffee.ID, Qty: "6"}, {OrderLineID: tea.ID, Qty: "2.5"},
	}})
	if err != nil || o1.Status != api.StatusPartial || len(o1.Receipts) != 1 {
		t.Fatalf("first receipt: %v %v", o1.Status, err)
	}
	r1 := o1.Receipts[0]
	if r1.Number != "GR-00001" || r1.Total != 30000+20833 || !r1.BillID.Valid { // 2.5 x 8.333 = 20832.5 -> 20833
		t.Fatalf("receipt %+v", r1)
	}
	if got := w.stockOf(t, w.a.coffee); got != "6.000" {
		t.Fatalf("coffee %s", got)
	}
	if got := w.stockOf(t, w.a.tea); got != "2.500" {
		t.Fatalf("tea %s", got)
	}
	// The bill is due in 14 days (supplier term), business time.
	loc, _ := time.LoadLocation("Asia/Jakarta")
	wantDue := time.Now().In(loc).AddDate(0, 0, 14).Format("2006-01-02")
	if got := w.str(t, w.a.biz, `select due_date::text from supplier_bills where business_id = $1 and receipt_id = $2`, w.a.biz, r1.ID); got != wantDue {
		t.Fatalf("due %s, want %s", got, wantDue)
	}

	// The same receipt id again changes nothing.
	again, err := w.receive(t, o, r1.ID, api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: coffee.ID, Qty: "6"}, {OrderLineID: tea.ID, Qty: "2.5"}}})
	if err != nil || len(again.Receipts) != 1 || w.stockOf(t, w.a.coffee) != "6.000" {
		t.Fatalf("resend: %v %v", len(again.Receipts), err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from purchase_receipts where business_id = $1`, w.a.biz); n != 1 {
		t.Fatalf("%d receipts after a resend", n)
	}

	// More than ordered is refused and writes nothing.
	if _, err := w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: coffee.ID, Qty: "4.001"}}}); !isCode(err, "receive_exceeds_ordered") {
		t.Fatalf("over receive: %v", err)
	}
	if w.stockOf(t, w.a.coffee) != "6.000" {
		t.Fatal("a refused receipt changed stock")
	}
	// A receipt id of another order is refused.
	other := w.ordered(t, false)
	if _, err := w.receive(t, other, r1.ID, api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: lineOf(other, api.KindVariant, w.a.coffee).ID, Qty: "1"}}}); !isCode(err, "receipt_id_taken") {
		t.Fatalf("receipt id of another order: %v", err)
	}
	// A cancel after a receipt is refused; the order still takes the rest.
	if _, err := w.svc.CancelOrder(context.Background(), w.a.biz, o.ID, nil); !isCode(err, "order_not_cancellable") {
		t.Fatalf("cancel after receive: %v", err)
	}

	// Second delivery: the rest, with a different price for the tea.
	price := int64(8000)
	o2, err := w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{
		{OrderLineID: coffee.ID, Qty: "4"}, {OrderLineID: tea.ID, Qty: "2", UnitCost: &price}, {OrderLineID: beans.ID, Qty: "1000"},
	}})
	if err != nil || o2.Status != api.StatusReceived || len(o2.Receipts) != 2 {
		t.Fatalf("second receipt: %v %v", o2.Status, err)
	}
	if got := w.stockOf(t, w.a.coffee); got != "10.000" {
		t.Fatalf("coffee %s", got)
	}
	if got := w.stockOf(t, w.a.tea); got != "4.500" {
		t.Fatalf("tea %s", got)
	}
	if got := w.count(t, w.a.biz, `select on_hand from fnb_ingredients where business_id = $1 and id = $2`, w.a.biz, w.beans); got != 1000 {
		t.Fatalf("beans %d", got)
	}
	if n := w.count(t, w.a.biz, `select count(*) from fnb_ingredient_movements where business_id = $1 and reason = 'receive' and ref_type = 'purchase_receipt'`, w.a.biz); n != 1 {
		t.Fatalf("%d ingredient receipts", n)
	}
	// Second receipt total: 4 x 5000 + 2 x 8000 + 1000 x 2.
	if r2 := o2.Receipts[1]; r2.Total != 20000+16000+2000 {
		t.Fatalf("second total %d", r2.Total)
	}
	// Done: no more receipts, then close is a no-op state change that sticks.
	if _, err := w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: coffee.ID, Qty: "1"}}}); !isCode(err, "order_not_receivable") {
		t.Fatalf("receive after all: %v", err)
	}
	if c, err := w.svc.CloseOrder(context.Background(), w.a.biz, o.ID, nil); err != nil || c.Status != api.StatusClosed {
		t.Fatalf("close: %v %v", c.Status, err)
	}
	w.stockMatches(t)
	// The core ledger announced each movement and the module its receipts.
	if n := w.count(t, w.a.biz, `select count(*) from outbox_events where business_id = $1 and type = 'purchase.received'`, w.a.biz); n != 2 {
		t.Fatalf("%d purchase.received events", n)
	}
	if n := w.count(t, w.a.biz, `select count(*) from stock_movements where business_id = $1 and reason = 'purchase' and ref_type = 'purchase_receipt'`, w.a.biz); n != 4 {
		t.Fatalf("%d purchase movements", n)
	}
}

func TestPurchasingCancelAndDraftRules(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	d, err := w.svc.CreateOrder(ctx, w.a.biz, api.OrderInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet}, nil, api.Actor{})
	if err != nil || d.Status != api.StatusDraft {
		t.Fatalf("draft: %v %v", d.Status, err)
	}
	if _, err := w.svc.PlaceOrder(ctx, w.a.biz, d.ID, nil); !isCode(err, "order_empty") {
		t.Fatalf("place an empty order: %v", err)
	}
	// Edit the draft, replacing the lines.
	d, err = w.svc.SetOrder(ctx, w.a.biz, d.ID, api.OrderInput{SupplierID: w.sup, OutletID: w.a.outlet, Note: "Pagi",
		Lines: []api.LineInput{{Kind: api.KindVariant, ItemID: w.a.coffee, Qty: "3", UnitCost: 1000}}}, nil)
	if err != nil || len(d.Lines) != 1 || d.Total != 3000 || d.Note != "Pagi" {
		t.Fatalf("set: %+v %v", d, err)
	}
	if d, err = w.svc.PlaceOrder(ctx, w.a.biz, d.ID, nil); err != nil || d.Status != api.StatusOrdered {
		t.Fatalf("place: %v %v", d.Status, err)
	}
	if again, err := w.svc.PlaceOrder(ctx, w.a.biz, d.ID, nil); err != nil || again.Status != api.StatusOrdered {
		t.Fatalf("place twice: %v", err)
	}
	if _, err := w.svc.SetOrder(ctx, w.a.biz, d.ID, api.OrderInput{SupplierID: w.sup, OutletID: w.a.outlet}, nil); !isCode(err, "order_not_draft") {
		t.Fatalf("edit an ordered order: %v", err)
	}
	if _, err := w.svc.CloseOrder(ctx, w.a.biz, d.ID, nil); !isCode(err, "order_not_closable") {
		t.Fatalf("close before any receipt: %v", err)
	}
	// Cancelled before anything arrived: nothing in stock, nothing owed, and it stays cancelled.
	c, err := w.svc.CancelOrder(ctx, w.a.biz, d.ID, nil)
	if err != nil || c.Status != api.StatusCancelled {
		t.Fatalf("cancel: %v %v", c.Status, err)
	}
	if again, err := w.svc.CancelOrder(ctx, w.a.biz, d.ID, nil); err != nil || again.Status != api.StatusCancelled {
		t.Fatalf("cancel twice: %v", err)
	}
	if _, err := w.svc.PlaceOrder(ctx, w.a.biz, d.ID, nil); !isCode(err, "order_not_draft") {
		t.Fatalf("place a cancelled order: %v", err)
	}
	if _, err := w.receive(t, d, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: c.Lines[0].ID, Qty: "1"}}}); !isCode(err, "order_not_receivable") {
		t.Fatalf("receive a cancelled order: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from stock_movements where business_id = $1 and reason = 'purchase'`, w.a.biz); n != 0 {
		t.Fatalf("%d stock movements from a cancelled order", n)
	}
	// Bad input.
	bad := []api.LineInput{
		{Kind: api.KindVariant, ItemID: w.a.coffee, Qty: "0"},
		{Kind: api.KindVariant, ItemID: w.a.coffee, Qty: "1.5555"},
		{Kind: api.KindVariant, ItemID: w.a.coffee, Qty: "1", UnitCost: -1},
		{Kind: api.KindVariant, ItemID: uuid.New(), Qty: "1"},
		{Kind: api.KindIngredient, ItemID: w.beans, Qty: "1.5"},
		{Kind: "x", ItemID: w.a.coffee, Qty: "1"},
	}
	for i, l := range bad {
		if _, err := w.svc.CreateOrder(ctx, w.a.biz, api.OrderInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet, Lines: []api.LineInput{l}}, nil, api.Actor{}); err == nil {
			t.Errorf("bad line %d accepted", i)
		}
	}
	// A variant that keeps no stock cannot be bought.
	w.exec(t, w.a.biz, `update products set track_stock = false where business_id = $1`, w.a.biz)
	if _, err := w.svc.CreateOrder(ctx, w.a.biz, api.OrderInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet,
		Lines: []api.LineInput{{Kind: api.KindVariant, ItemID: w.a.coffee, Qty: "1"}}}, nil, api.Actor{}); !isCode(err, "variant_not_tracked") {
		t.Fatalf("untracked variant: %v", err)
	}
	// The same order id sent again returns the stored draft.
	id := uuid.New()
	in := api.OrderInput{ID: id, SupplierID: w.sup, OutletID: w.a.outlet}
	first, err := w.svc.CreateOrder(ctx, w.a.biz, in, nil, api.Actor{})
	second, err2 := w.svc.CreateOrder(ctx, w.a.biz, in, nil, api.Actor{})
	if err != nil || err2 != nil || first.ID != second.ID || first.Number != second.Number {
		t.Fatalf("create twice: %v %v", err, err2)
	}
}

func TestPurchasingUpdateCostIsOptIn(t *testing.T) {
	w := newPurchasingWorld(t)
	o := w.ordered(t, true)
	coffee, beans := lineOf(o, api.KindVariant, w.a.coffee), lineOf(o, api.KindIngredient, w.beans)
	cost := func() int {
		return w.count(t, w.a.biz, `select cost from product_variants where business_id = $1 and id = $2`, w.a.biz, w.a.coffee)
	}
	if cost() != 6000 {
		t.Fatalf("seed cost %d", cost())
	}
	// Without the box the cost stays.
	if _, err := w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: coffee.ID, Qty: "1"}}}); err != nil || cost() != 6000 {
		t.Fatalf("no update: %d %v", cost(), err)
	}
	// With it the cost follows the last purchase, for the variant and the ingredient.
	o2, err := w.receive(t, o, uuid.New(), api.ReceiveInput{UpdateCost: true, Lines: []api.ReceiveLine{
		{OrderLineID: coffee.ID, Qty: "1"}, {OrderLineID: beans.ID, Qty: "500"},
	}})
	if err != nil || cost() != 5000 || !o2.Receipts[1].CostUpdated {
		t.Fatalf("update: %d %v", cost(), err)
	}
	if k := w.count(t, w.a.biz, `select cost_per_k from fnb_ingredients where business_id = $1 and id = $2`, w.a.biz, w.beans); k != 2000 {
		t.Fatalf("cost_per_k %d", k)
	}
}

func TestPurchasingPayablesBalanceAndAging(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	o := w.ordered(t, false)
	coffee, tea := lineOf(o, api.KindVariant, w.a.coffee), lineOf(o, api.KindVariant, w.a.tea)
	// A receipt due 40 days ago (31-60 bucket) and one due in 3 days.
	loc, _ := time.LoadLocation("Asia/Jakarta")
	today := time.Now().In(loc)
	old := today.AddDate(0, 0, -40)
	soon := today.AddDate(0, 0, 3)
	o1, err := w.receive(t, o, uuid.New(), api.ReceiveInput{DueDate: &old, Lines: []api.ReceiveLine{{OrderLineID: coffee.ID, Qty: "10"}}}) // 50.000
	if err != nil {
		t.Fatal(err)
	}
	o2, err := w.receive(t, o, uuid.New(), api.ReceiveInput{DueDate: &soon, Lines: []api.ReceiveLine{{OrderLineID: tea.ID, Qty: "4.5"}}}) // 37.499
	if err != nil {
		t.Fatal(err)
	}
	b1, b2 := o1.Receipts[0].BillID.UUID, o2.Receipts[1].BillID.UUID

	sum, err := w.svc.Summary(ctx, w.a.biz, nil)
	if err != nil || sum.Outstanding != 87499 || sum.Overdue != 50000 || sum.OverdueCount != 1 || sum.DueSoon != 37499 ||
		sum.Aging.Days31To60 != 50000 || sum.Aging.Current != 37499 || sum.Aging.Days1To30 != 0 {
		t.Fatalf("summary %+v %v", sum, err)
	}
	bills, err := w.svc.Bills(ctx, w.a.biz, api.BillFilter{})
	if err != nil || len(bills) != 2 || bills[0].ID != b1 || bills[0].Status != api.BillsOverdue || bills[0].DaysOverdue != 40 || bills[1].Status != api.BillsOpen {
		t.Fatalf("bills %+v %v", bills, err)
	}
	if sups, err := w.svc.Suppliers(ctx, w.a.biz, false); err != nil || sups[0].Outstanding != 87499 || sups[0].Overdue != 50000 {
		t.Fatalf("supplier %+v %v", sups, err)
	}
	if _, err := w.svc.UpdateSupplier(ctx, w.a.biz, w.sup, api.SupplierPatch{Archived: ptr(true)}); !isCode(err, "supplier_has_open_items") {
		t.Fatalf("archive a supplier with debt: %v", err)
	}

	// Pay part, then too much, then the same payment again.
	pid := uuid.New()
	b, err := w.svc.Pay(ctx, w.a.biz, b1, api.PaymentInput{ID: pid, Amount: 20000, Method: api.MethodCash}, nil, api.Actor{})
	if err != nil || b.Paid != 20000 || b.Balance != 30000 || b.Status != api.BillsOverdue || len(b.Payments) != 1 {
		t.Fatalf("pay: %+v %v", b, err)
	}
	if b, err = w.svc.Pay(ctx, w.a.biz, b1, api.PaymentInput{ID: pid, Amount: 20000, Method: api.MethodCash}, nil, api.Actor{}); err != nil || b.Paid != 20000 {
		t.Fatalf("same payment again: %+v %v", b, err)
	}
	if _, err := w.svc.Pay(ctx, w.a.biz, b1, api.PaymentInput{ID: pid, Amount: 5, Method: api.MethodCash}, nil, api.Actor{}); !isCode(err, "payment_id_taken") {
		t.Fatalf("payment id with another amount: %v", err)
	}
	if _, err := w.svc.Pay(ctx, w.a.biz, b1, api.PaymentInput{ID: uuid.New(), Amount: 30001, Method: api.MethodTransfer}, nil, api.Actor{}); !isCode(err, "payment_exceeds_balance") {
		t.Fatalf("overpay: %v", err)
	}
	for _, bad := range []api.PaymentInput{{ID: uuid.New(), Amount: 0, Method: "cash"}, {ID: uuid.New(), Amount: 10, Method: "gold"}, {Amount: 10, Method: "cash"}} {
		if _, err := w.svc.Pay(ctx, w.a.biz, b1, bad, nil, api.Actor{}); !isCode(err, "invalid_payment") {
			t.Fatalf("bad payment %+v: %v", bad, err)
		}
	}
	if b, err = w.svc.Pay(ctx, w.a.biz, b1, api.PaymentInput{ID: uuid.New(), Amount: 30000, Method: api.MethodTransfer, Note: "lunas"}, nil, api.Actor{}); err != nil || b.Status != api.BillsPaid || b.Balance != 0 {
		t.Fatalf("settle: %+v %v", b, err)
	}
	// The balance of every bill is its amount minus its payments.
	if n := w.count(t, w.a.biz, `select count(*) from supplier_bills b where b.business_id = $1 and b.paid <>
		coalesce((select sum(amount) from supplier_payments p where p.business_id = b.business_id and p.bill_id = b.id), 0)`, w.a.biz); n != 0 {
		t.Fatalf("%d bills whose paid is not the sum of their payments", n)
	}
	sum, _ = w.svc.Summary(ctx, w.a.biz, nil)
	if sum.Outstanding != 37499 || sum.Overdue != 0 || sum.OpenCount != 1 {
		t.Fatalf("summary after paying %+v", sum)
	}
	if paid, err := w.svc.Bills(ctx, w.a.biz, api.BillFilter{Status: api.BillsPaid}); err != nil || len(paid) != 1 {
		t.Fatalf("paid bills %v %v", paid, err)
	}
	// A payment is append-only, in the database too.
	err = tenant.New(w.d.App).Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update supplier_payments set amount = 1 where id = $1`, pid)
		return err
	})
	if err == nil {
		t.Fatal("a payment was updated")
	}
	_ = b2
	// The accounting module gets both events with what it needs.
	if n := w.count(t, w.a.biz, `select count(*) from outbox_events where business_id = $1 and type = 'supplier_payment.created'`, w.a.biz); n != 2 {
		t.Fatalf("%d supplier_payment.created events", n)
	}
	if got := w.str(t, w.a.biz, `select payload->>'bill_balance' from outbox_events where business_id = $1 and type = 'supplier_payment.created' order by recorded_at, id limit 1`, w.a.biz); got != "30000" {
		t.Fatalf("event balance %s", got)
	}
	if got := w.str(t, w.a.biz, `select payload->>'total' from outbox_events where business_id = $1 and type = 'purchase.received' order by recorded_at, id limit 1`, w.a.biz); got != "50000" {
		t.Fatalf("received total %s", got)
	}
}

func ptr[T any](v T) *T { return &v }

func TestPurchasingConcurrentPaymentsNeverPassTheBalance(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	o := w.ordered(t, false)
	rec, err := w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: lineOf(o, api.KindVariant, w.a.coffee).ID, Qty: "10"}}}) // 50.000
	if err != nil {
		t.Fatal(err)
	}
	bill := rec.Receipts[0].BillID.UUID
	var wg sync.WaitGroup
	results := make([]error, 4)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, results[i] = w.svc.Pay(ctx, w.a.biz, bill, api.PaymentInput{ID: uuid.New(), Amount: 20000, Method: api.MethodCash}, nil, api.Actor{})
		}()
	}
	wg.Wait()
	ok := 0
	for _, e := range results {
		if e == nil {
			ok++
		} else if !isCode(e, "payment_exceeds_balance") {
			t.Fatalf("unexpected: %v", e)
		}
	}
	if ok != 2 {
		t.Fatalf("%d payments of 20.000 succeeded against 50.000", ok)
	}
}

func TestPurchasingOutletScope(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	o := w.ordered(t, false)
	elsewhere := []uuid.UUID{w.a.otherOutlet}
	if _, err := w.svc.Order(ctx, w.a.biz, o.ID, elsewhere); !isCode(err, "not_found") {
		t.Fatalf("order outside the scope: %v", err)
	}
	if list, err := w.svc.Orders(ctx, w.a.biz, api.OrderFilter{Outlets: elsewhere}); err != nil || len(list) != 0 {
		t.Fatalf("list outside the scope: %v %v", list, err)
	}
	if _, err := w.svc.Receive(ctx, w.a.biz, o.ID, api.ReceiveInput{ReceiptID: uuid.New(), Lines: []api.ReceiveLine{{OrderLineID: o.Lines[0].ID, Qty: "1"}}}, elsewhere, api.Actor{}); !isCode(err, "not_found") {
		t.Fatalf("receive outside the scope: %v", err)
	}
	if _, err := w.svc.CreateOrder(ctx, w.a.biz, api.OrderInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet}, elsewhere, api.Actor{}); err == nil {
		t.Fatal("created an order in an outlet outside the scope")
	}
	if list, err := w.svc.Orders(ctx, w.a.biz, api.OrderFilter{Outlets: []uuid.UUID{w.a.outlet}}); err != nil || len(list) != 1 {
		t.Fatalf("list inside the scope: %v %v", list, err)
	}
}

func TestPurchasingIsolatedSwitchedAndIngredientsOptional(t *testing.T) {
	w := newPurchasingWorld(t)
	ctx := context.Background()
	o := w.ordered(t, true)
	if _, err := w.receive(t, o, uuid.New(), api.ReceiveInput{UpdateCost: false, Lines: []api.ReceiveLine{{OrderLineID: lineOf(o, api.KindVariant, w.a.coffee).ID, Qty: "10"}}}); err != nil {
		t.Fatal(err)
	}

	// Business b has the module on and nothing of a's.
	if sups, err := w.svc.Suppliers(ctx, w.b.biz, true); err != nil || len(sups) != 0 {
		t.Fatalf("b sees %v %v", sups, err)
	}
	if _, err := w.svc.Order(ctx, w.b.biz, o.ID, nil); !isCode(err, "not_found") {
		t.Fatalf("b reads a's order: %v", err)
	}
	if _, err := w.svc.CreateOrder(ctx, w.b.biz, api.OrderInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.b.outlet}, nil, api.Actor{}); !isCode(err, "invalid_order") {
		t.Fatalf("b orders from a's supplier: %v", err)
	}
	if _, err := w.svc.Pay(ctx, w.b.biz, uuid.New(), api.PaymentInput{ID: uuid.New(), Amount: 1, Method: "cash"}, nil, api.Actor{}); !isCode(err, "bill_not_found") {
		t.Fatalf("b pays a bill: %v", err)
	}
	// As pos_app with b's context, the tables of a are empty to a raw query, and writes for a are refused.
	tables := []string{"purchase_suppliers", "purchase_orders", "purchase_order_lines", "purchase_receipts", "purchase_receipt_lines", "supplier_bills", "supplier_payments"}
	for _, table := range tables {
		var n int
		err := tenant.New(w.d.App).ReadTx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from `+table).Scan(&n)
		})
		if err != nil || n != 0 {
			t.Fatalf("%s as b: %d rows, %v", table, n, err)
		}
	}
	err := tenant.New(w.d.App).Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into purchase_suppliers (id, business_id, name) values ($1, $2, 'X')`, uuid.New(), w.a.biz)
		return err
	})
	if err == nil {
		t.Fatal("b inserted a supplier for a")
	}
	if sum, err := w.svc.Summary(ctx, w.b.biz, nil); err != nil || sum.Outstanding != 0 {
		t.Fatalf("b summary %+v %v", sum, err)
	}

	// Without fnb.recipes ingredients cannot be ordered or received; stock items still can.
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, recipesapi.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	beans := lineOf(o, api.KindIngredient, w.beans)
	if _, err := w.receive(t, o, uuid.New(), api.ReceiveInput{Lines: []api.ReceiveLine{{OrderLineID: beans.ID, Qty: "100"}}}); !isCode(err, "ingredients_not_available") {
		t.Fatalf("receive an ingredient with recipes off: %v", err)
	}
	if _, err := w.svc.CreateOrder(ctx, w.a.biz, api.OrderInput{ID: uuid.New(), SupplierID: w.sup, OutletID: w.a.outlet,
		Lines: []api.LineInput{{Kind: api.KindIngredient, ItemID: w.beans, Qty: "5"}}}, nil, api.Actor{}); !isCode(err, "ingredients_not_available") {
		t.Fatalf("order an ingredient with recipes off: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from fnb_ingredient_movements where business_id = $1 and reason = 'receive'`, w.a.biz); n != 0 {
		t.Fatalf("%d ingredient receipts with the module off", n)
	}
	if _, err := w.found.Modules.Enable(ctx, w.a.biz, recipesapi.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}

	// Module off: every call answers 409 module_not_active and nothing is lost.
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Suppliers(ctx, w.a.biz, false); !isCode(err, "module_not_active") {
		t.Fatalf("module off: %v", err)
	}
	if _, err := w.svc.Summary(ctx, w.a.biz, nil); !isCode(err, "module_not_active") {
		t.Fatalf("summary with the module off: %v", err)
	}
	if _, err := w.found.Modules.Enable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if got, err := w.svc.Order(ctx, w.a.biz, o.ID, nil); err != nil || len(got.Receipts) != 1 {
		t.Fatalf("after switching on again: %v %v", got.Receipts, err)
	}
}
