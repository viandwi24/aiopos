//go:build integration

package main

// MOD-09 (docs/specs/modules/finance-accounting.md): the journal follows sales, refunds, voids, cash,
// kasbon and purchases through the outbox subscription main.go wires, exactly once per source, every
// entry balanced; profit and loss equals the core sales summary; isolation between businesses as pos_app.
// Real Postgres.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/customers"
	customersapi "pos/api/internal/core/customers/api"
	"pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	reportsapi "pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/accounting"
	"pos/api/internal/modules/accounting/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

// Codes of the default chart (accounting/chart.go).
const (
	accCash, accBank, accRec, accInv = "1-1000", "1-1100", "1-1200", "1-1300"
	accPayable, accTax, accEquity    = "2-1000", "2-1100", "3-1000"
	accSales, accDiscount, accRet    = "4-1000", "4-1100", "4-1200"
	accCOGS, accOpex, accLoss        = "5-1000", "6-1000", "6-1100"
	accBadDebt, accCashVar, accRound = "6-1200", "6-1300", "6-1400"
)

type accWorld struct {
	*kasbonWorld
	found *foundation
	svc   *accounting.Service
	loc   *time.Location
}

func newAccWorld(t *testing.T) *accWorld {
	t.Helper()
	k := newKasbonWorld(t)
	found, err := newFoundation(tenant.New(k.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Jakarta")
	w := &accWorld{kasbonWorld: k, found: found, svc: accounting.NewService(tenant.New(k.d.App), found.Modules, nil), loc: loc}
	// Recording starts 30 days back so a test can date a sale in the past; the tea gets a cost too, so
	// the core profit report (lines with a cost only) and the books speak about the same lines.
	for _, biz := range []uuid.UUID{k.a.biz, k.b.biz} {
		w.exec(t, biz, `insert into accounting_settings (business_id, start_at) values ($1, now() - interval '30 days')`, biz)
	}
	w.exec(t, k.a.biz, `update product_variants set cost = 8000 where id = $1`, k.a.tea)
	return w
}

func (w *accWorld) settle(t *testing.T) {
	t.Helper()
	settle(t, w.found, w.d.Owner, w.a.biz, w.b.biz)
}

// net is the debit-minus-credit of an entry per account code; nil when there is no such entry.
func (w *accWorld) net(t *testing.T, biz uuid.UUID, srcType string, srcID uuid.UUID, kind string) map[string]int64 {
	t.Helper()
	rows, err := w.d.Owner.Query(context.Background(), `select a.code, sum(l.debit - l.credit)::bigint
		from accounting_entries e join accounting_lines l on l.business_id = e.business_id and l.entry_id = e.id
		join accounting_accounts a on a.business_id = l.business_id and a.id = l.account_id
		where e.business_id = $1 and e.source_type = $2 and e.source_id = $3 and e.kind = $4 group by a.code`, biz, srcType, srcID, kind)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out map[string]int64
	for rows.Next() {
		var code string
		var v int64
		if err := rows.Scan(&code, &v); err != nil {
			t.Fatal(err)
		}
		if out == nil {
			out = map[string]int64{}
		}
		out[code] = v
	}
	return out
}

func (w *accWorld) expect(t *testing.T, what string, got, want map[string]int64) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: entry %v, want %v", what, got, want)
	}
}

func (w *accWorld) entries(t *testing.T, biz uuid.UUID) int {
	t.Helper()
	return w.count(t, biz, `select count(*) from accounting_entries where business_id = $1`, biz)
}

// balanced fails when any entry of the business has debits different from credits.
func (w *accWorld) balanced(t *testing.T, biz uuid.UUID) {
	t.Helper()
	if n := w.count(t, biz, `select count(*) from (select entry_id from accounting_lines where business_id = $1
		group by entry_id having sum(debit) <> sum(credit)) x`, biz); n != 0 {
		t.Fatalf("%d entries that do not balance", n)
	}
	if n := w.count(t, biz, `select count(*) from accounting_entries e where e.business_id = $1
		and not exists (select 1 from accounting_lines l where l.business_id = e.business_id and l.entry_id = e.id)`, biz); n != 0 {
		t.Fatalf("%d entries without lines", n)
	}
}

// deliver runs the subscription again with an event, as the dispatcher would after a crash.
func (w *accWorld) deliver(t *testing.T, biz uuid.UUID, typ string, payload map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(payload)
	ev := events.Event{ID: uuid.New(), Type: typ, BusinessID: biz, OccurredAt: time.Now(), Payload: raw}
	mod := accounting.Module()
	if err := tenant.New(w.d.App).Tx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		return mod.Subscriptions[0].Handle(ctx, tx, ev)
	}); err != nil {
		t.Fatal(err)
	}
}

func (w *accWorld) range5(t *testing.T) (from, to time.Time) {
	now := time.Now().In(w.loc)
	return time.Date(now.Year(), now.Month(), now.Day()-5, 0, 0, 0, 0, time.UTC), time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
}

func TestAccountingJournalsEveryKindOfSource(t *testing.T) {
	w := newAccWorld(t)
	ctx := context.Background()
	shift := w.shift

	// A cash sale of Rp55.500: 2 coffees (cost 6.000), 1 tea (cost 8.000), tax 5.500.
	cash := w.a.sale()
	cash.order["shift_id"] = shift
	cash.payments[0]["shift_id"] = shift
	want(t, w.push(t, w.a, w.cashier, cash), syncapi.Applied, "")
	// The same total paid half cash, half card.
	mixed := w.mixedSale(t, shift, time.Now().Add(-3*time.Hour))
	// Kasbon: all of it on credit.
	due := time.Now().AddDate(0, 0, 7).Format(time.DateOnly)
	kas, kasbonPay := w.kasbonSale(w.customer, due)
	want(t, w.pushSale(t, w.cashier, kas), syncapi.Applied, "")
	w.settle(t)

	rest := func(m map[string]int64) map[string]int64 { // what every Rp55.500 sale books besides the money
		m[accSales], m[accTax], m[accCOGS], m[accInv] = -50000, -5500, 20000, -20000
		return m
	}
	t.Run("sales book payments, revenue, tax and cost of goods", func(t *testing.T) {
		w.expect(t, "cash sale", w.net(t, w.a.biz, "order", cash.id(), "post"), rest(map[string]int64{accCash: 55500}))
		w.expect(t, "mixed payment", w.net(t, w.a.biz, "order", mixed.id(), "post"), rest(map[string]int64{accCash: 20000, accBank: 35500}))
		w.expect(t, "kasbon sale", w.net(t, w.a.biz, "order", kas.id(), "post"), rest(map[string]int64{accRec: 55500}))
		_ = kasbonPay
		if n := w.entries(t, w.a.biz); n != 3 {
			t.Fatalf("%d entries after three sales, want 3", n)
		}
		w.balanced(t, w.a.biz)
	})

	t.Run("a redelivered event writes nothing", func(t *testing.T) {
		before := w.entries(t, w.a.biz)
		for i := 0; i < 2; i++ {
			w.deliver(t, w.a.biz, "order.paid", map[string]any{"order_id": cash.id()})
			w.deliver(t, w.a.biz, "payment.captured", map[string]any{"payment_id": uuid.New(), "order_id": cash.id()})
		}
		if n := w.entries(t, w.a.biz); n != before {
			t.Fatalf("redelivery wrote %d entries", n-before)
		}
	})

	var later uuid.UUID // the shift opened after the first one closed
	coffee, tea := mixed.lines[0]["id"].(uuid.UUID), mixed.lines[1]["id"].(uuid.UUID)
	t.Run("a partial refund back to stock, and one that is lost", func(t *testing.T) {
		body := refundBody(mixed.id(), shift, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("cash", 16650))
		want(t, w.send(t, "refund.create", w.cashier, w.supervisor, body), syncapi.Applied, "")
		lost := refundBody(mixed.id(), shift, "returned", 22200, []map[string]any{rline(tea, "1")}, rpay("card", 22200))
		lost["refund"].(map[string]any)["restock"] = false
		want(t, w.send(t, "refund.create", w.cashier, w.supervisor, lost), syncapi.Applied, "")
		w.settle(t)
		ids := w.refundIDs(t)
		if len(ids) != 2 {
			t.Fatalf("%d refunds", len(ids))
		}
		w.expect(t, "coffee back to stock", w.net(t, w.a.biz, "refund", ids[0], "post"),
			map[string]int64{accRet: 15000, accTax: 1650, accCash: -16650, accCOGS: -6000, accInv: 6000})
		w.expect(t, "tea lost", w.net(t, w.a.biz, "refund", ids[1], "post"),
			map[string]int64{accRet: 20000, accTax: 2200, accBank: -22200, accCOGS: -8000, accLoss: 8000})
		w.balanced(t, w.a.biz)
	})

	t.Run("cash in and out, a late payment, a shift that closes short", func(t *testing.T) {
		out, in := uuid.New(), uuid.New()
		want(t, w.send(t, "cash.movement", w.cashier, w.supervisor, map[string]any{"id": out, "shift_id": shift, "kind": "pay_out", "amount": 20000,
			"category": "belanja", "created_at": time.Now().Add(-time.Minute).UTC()}), syncapi.Applied, "")
		want(t, w.send(t, "cash.movement", w.cashier, uuid.Nil, map[string]any{"id": in, "shift_id": shift, "kind": "pay_in", "amount": 50000,
			"category": "setoran", "created_at": time.Now().Add(-time.Minute).UTC()}), syncapi.Applied, "")
		// A payment of the cash sale that reached the server after the sale was journaled.
		late := uuid.New()
		w.exec(t, w.a.biz, `insert into payments (id, business_id, outlet_id, order_id, method_code, amount, created_at)
			values ($1, $2, $3, $4, 'card', 700, now())`, late, w.a.biz, w.a.outlet, cash.id())
		want(t, w.closeShift(t, w.owner, shift, 1, ""), syncapi.Applied, "")
		w.settle(t)
		w.deliver(t, w.a.biz, "payment.captured", map[string]any{"payment_id": late, "order_id": cash.id()})
		w.deliver(t, w.a.biz, "payment.captured", map[string]any{"payment_id": late, "order_id": cash.id()})

		w.expect(t, "pay out", w.net(t, w.a.biz, "cash_movement", out, "post"), map[string]int64{accOpex: 20000, accCash: -20000})
		w.expect(t, "pay in", w.net(t, w.a.biz, "cash_movement", in, "post"), map[string]int64{accCash: 50000, accEquity: -50000})
		w.expect(t, "late payment", w.net(t, w.a.biz, "payment", late, "post"), map[string]int64{accBank: 700, accRound: -700})
		var variance int64
		if err := w.d.Owner.QueryRow(ctx, `select variance from shifts where id = $1`, shift).Scan(&variance); err != nil || variance >= 0 {
			t.Fatalf("variance %d %v", variance, err)
		}
		w.expect(t, "shift variance", w.net(t, w.a.biz, "shift_close", shift, "post"), map[string]int64{accCash: variance, accCashVar: -variance})
		w.balanced(t, w.a.biz)
	})

	t.Run("kasbon paid in part and written off", func(t *testing.T) {
		var rid uuid.UUID
		if err := w.d.Owner.QueryRow(ctx, `select id from receivables where order_id = $1`, kas.id()).Scan(&rid); err != nil {
			t.Fatal(err)
		}
		pay := uuid.New()
		later = w.open(t, w.cashier, 1000) // the first shift is closed now
		other := later
		want(t, w.repay(t, map[string]any{"customer_id": w.customer, "shift_id": other, "payments": []map[string]any{
			{"id": pay, "receivable_id": rid, "method_code": "cash", "amount": 20000, "tendered": 50000, "change_due": 30000}}}), syncapi.Applied, "")
		owner := customersapi.Actor{MembershipID: w.owner, Perms: auth.Effective(auth.RoleOwner, nil, nil), Scope: auth.ScopeAll()}
		if _, err := customers.New(tenant.New(w.d.App)).WriteOff(ctx, w.a.biz, rid, "pindah kota", owner); err != nil {
			t.Fatal(err)
		}
		w.settle(t)
		w.expect(t, "kasbon payment", w.net(t, w.a.biz, "receivable_payment", pay, "post"), map[string]int64{accCash: 20000, accRec: -20000})
		w.expect(t, "write off", w.net(t, w.a.biz, "receivable_writeoff", rid, "post"), map[string]int64{accBadDebt: 35500, accRec: -35500})
		bal, err := w.svc.Ledger(ctx, w.a.biz, w.accountID(t, accRec), time.Now().AddDate(0, 0, -5), time.Now().AddDate(0, 0, 1), nil, 100, 0)
		if err != nil || bal.Closing != 0 {
			t.Fatalf("kasbon receivable left %d (%v)", bal.Closing, err)
		}
	})

	t.Run("profit and loss equals the core sales summary", func(t *testing.T) {
		from, to := w.range5(t)
		pl, err := w.svc.ProfitLoss(ctx, w.a.biz, from, to, nil)
		if err != nil {
			t.Fatal(err)
		}
		core, err := reports.New(tenant.New(w.d.App), platform.Business{}).SalesSummary(ctx, w.a.biz,
			reportsapi.SalesQuery{From: from.Format(time.DateOnly), To: to.Format(time.DateOnly), ShowProfit: true})
		if err != nil {
			t.Fatal(err)
		}
		if pl.NetSales != core.NetSales {
			t.Fatalf("net sales: books %d, core report %d", pl.NetSales, core.NetSales)
		}
		if core.GrossProfit == nil || pl.GrossProfit != *core.GrossProfit {
			t.Fatalf("gross profit: books %d, core report %v", pl.GrossProfit, core.GrossProfit)
		}
		// 3 sales x 50.000 less the refunded 15.000 and 20.000; cost 3 x 20.000 less the 14.000 back.
		if pl.NetSales != 115000 || pl.TotalCOGS != 46000 {
			t.Fatalf("net sales %d cogs %d, want 115000 and 46000", pl.NetSales, pl.TotalCOGS)
		}
		if pl.NetProfit != pl.GrossProfit-pl.TotalExpenses {
			t.Fatalf("net profit %d", pl.NetProfit)
		}
		bs, err := w.svc.BalanceSheet(ctx, w.a.biz, to, nil)
		if err != nil || !bs.Balanced || bs.CurrentEarnings != pl.NetProfit {
			t.Fatalf("balance sheet %+v %v", bs, err)
		}
	})

	t.Run("a void of a journaled order is reversed once", func(t *testing.T) {
		before := w.entries(t, w.a.biz)
		for i := 0; i < 2; i++ {
			w.deliver(t, w.a.biz, "order.voided", map[string]any{"order_id": cash.id()})
		}
		if n := w.entries(t, w.a.biz); n != before+1 {
			t.Fatalf("%d entries after two void events, want one more", n-before)
		}
		sale, rev := w.net(t, w.a.biz, "order", cash.id(), "post"), w.net(t, w.a.biz, "order", cash.id(), "reversal")
		for code, v := range sale {
			if rev[code] != -v {
				t.Fatalf("account %s: sale %d, reversal %d", code, v, rev[code])
			}
		}
		// A void of an order that was never paid has no sale to reverse.
		open, _, _ := w.openBill(t, later)
		w.deliver(t, w.a.biz, "order.voided", map[string]any{"order_id": open})
		if n := w.entries(t, w.a.biz); n != before+1 {
			t.Fatalf("void of an open bill wrote an entry")
		}
		w.balanced(t, w.a.biz)
	})
}

func (w *accWorld) refundIDs(t *testing.T) []uuid.UUID {
	t.Helper()
	rows, err := w.d.Owner.Query(context.Background(), `select id from refunds where business_id = $1 order by created_at, id`, w.a.biz)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	// created_at ties are broken by id; the coffee refund was sent first, so look it up by amount instead.
	if len(ids) == 2 {
		var first uuid.UUID
		if err := w.d.Owner.QueryRow(context.Background(), `select id from refunds where business_id = $1 and total = 16650`, w.a.biz).Scan(&first); err == nil && first != ids[0] {
			ids[0], ids[1] = ids[1], ids[0]
		}
	}
	return ids
}

func (w *accWorld) accountID(t *testing.T, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.d.Owner.QueryRow(context.Background(), `select id from accounting_accounts where business_id = $1 and code = $2`, w.a.biz, code).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

var _ = api.Key
