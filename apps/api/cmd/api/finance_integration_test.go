//go:build integration

package main

// PAR-03 simple finance (docs/specs/finance.md): the finance book, the profit and loss report and the
// stock value, over real Postgres as pos_app. Sales are pushed the way a tablet pushes them so the
// figures are what the server really stored.

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	"pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

type financeRig struct {
	w   *salesWorld
	svc *reports.Service
	ctx context.Context
}

func newFinanceRig(t *testing.T) *financeRig {
	t.Helper()
	w := newSalesWorld(t)
	svc := reports.New(tenant.New(w.d.App), platform.Business{})
	svc.SetClock(func() time.Time { return at(12, 0, 10) }) // 10 Dec 2026, 19:00 in Jakarta
	return &financeRig{w: w, svc: svc, ctx: context.Background()}
}

func (r *financeRig) actor(sh tenantShop) api.Actor {
	return api.Actor{MembershipID: uuid.NullUUID{UUID: sh.cashier, Valid: true}, Scope: auth.ScopeAll()}
}

func (r *financeRig) category(t *testing.T, biz uuid.UUID, name string) api.Category {
	t.Helper()
	cats, err := r.svc.Categories(r.ctx, biz, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cats {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no category %q in %+v", name, cats)
	return api.Category{}
}

func (r *financeRig) record(t *testing.T, sh tenantShop, cat api.Category, amount int64, day string) api.Entry {
	t.Helper()
	e, err := r.svc.RecordEntry(r.ctx, sh.biz, r.actor(sh), api.EntryInput{ID: uuid.New(), CategoryID: cat.ID, Amount: amount, OccurredOn: day, Note: "uji"})
	if err != nil {
		t.Fatalf("record %s %d: %v", cat.Name, amount, err)
	}
	return e
}

func problem(t *testing.T, err error, code string) {
	t.Helper()
	var e *apperr.Error
	if !errors.As(err, &e) {
		t.Fatalf("want problem %q, got %v", code, err)
	}
	if e.Code() != code {
		for _, f := range e.Fields() {
			if f.Code == code {
				return
			}
		}
		t.Fatalf("want problem %q, got %s %+v", code, e.Code(), e.Fields())
	}
}

func TestFinanceDefaultCategories(t *testing.T) {
	r := newFinanceRig(t)
	cats, err := r.svc.Categories(r.ctx, r.w.a.biz, false)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, c := range cats {
		names[c.Name] = c.Kind
	}
	want := map[string]string{"Sewa": "expense", "Listrik dan air": "expense", "Gaji": "expense", "Bahan dan belanja": "expense",
		"Transport": "expense", "Lain-lain": "expense", "Pemasukan lain": "income"}
	if len(names) != len(want) {
		t.Fatalf("categories %v", names)
	}
	for n, k := range want {
		if names[n] != k {
			t.Fatalf("category %q kind %q, want %q", n, names[n], k)
		}
	}
	// A new category: replay returns the stored one, a taken name is a conflict.
	id := uuid.New()
	c, err := r.svc.CreateCategory(r.ctx, r.w.a.biz, r.actor(r.w.a), id, "Pajak daerah", "expense")
	if err != nil || c.ID != id {
		t.Fatalf("create category: %+v %v", c, err)
	}
	if again, err := r.svc.CreateCategory(r.ctx, r.w.a.biz, r.actor(r.w.a), id, "Pajak daerah", "expense"); err != nil || again.ID != id {
		t.Fatalf("replay: %+v %v", again, err)
	}
	_, err = r.svc.CreateCategory(r.ctx, r.w.a.biz, r.actor(r.w.a), uuid.New(), " sewa ", "expense")
	problem(t, err, "conflict")
	// Business B has its own seven and cannot see A's new one.
	other, _ := r.svc.Categories(r.ctx, r.w.b.biz, false)
	if len(other) != 7 {
		t.Fatalf("business B sees %d categories", len(other))
	}
}

func TestFinanceProfitLossMatchesSalesReports(t *testing.T) {
	r := newFinanceRig(t)
	w := r.w
	day := at(3, 0, 3) // 10:00 in Jakarta, 3 Dec 2026
	// 2 coffee (cost 6.000 each) + 1 tea (no cost): subtotal 50.000, tax on top.
	a := w.a.sale().closedAt(day)
	want(t, w.push(t, w.a, w.a.cashier, a), syncapi.Applied, "")
	// One coffee given back the same day: Rp15.000 of goods, 1.650 tax (price excludes tax: added on top).
	refund := uuid.New()
	w.exec(t, w.a.biz, `insert into refunds (id, business_id, outlet_id, device_id, order_id, reason_code, total, lines_amount, tax,
		created_by, approved_by, created_at) values ($1, $2, $3, $4, $5, 'returned', 16650, 15000, 1650, $6, $6, $7)`,
		refund, w.a.biz, w.a.outlet, w.a.device, a.id(), w.a.cashier, day)
	w.exec(t, w.a.biz, `insert into refund_lines (id, business_id, refund_id, order_line_id, qty, amount, tax_amount)
		values ($1, $2, $3, $4, 1, 15000, 1650)`, uuid.New(), w.a.biz, refund, a.lines[0]["id"])

	rent := r.category(t, w.a.biz, "Sewa")
	power := r.category(t, w.a.biz, "Listrik dan air")
	other := r.category(t, w.a.biz, "Pemasukan lain")
	r.record(t, w.a, rent, 1_000_000, "2026-12-03")
	r.record(t, w.a, power, 250_000, "2026-12-03")
	r.record(t, w.a, other, 75_000, "2026-12-03")
	wrong := r.record(t, w.a, power, 999, "2026-12-03") // reversed below: nets to zero
	r.record(t, w.a, rent, 500_000, "2026-12-04")       // outside the range below
	if _, err := r.svc.VoidEntry(r.ctx, w.a.biz, r.actor(w.a), wrong.ID, api.VoidInput{ID: uuid.New(), Reason: "salah catat"}); err != nil {
		t.Fatal(err)
	}

	q := api.SalesQuery{From: "2026-12-03", To: "2026-12-03", ShowProfit: true}
	pl, err := r.svc.ProfitLoss(r.ctx, w.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := r.svc.SalesSummary(r.ctx, w.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	prod, err := r.svc.SalesByProduct(r.ctx, w.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	if pl.NetSales != sum.NetSales || pl.NetSales != prod.Totals.NetSales {
		t.Fatalf("net sales: P&L %d, summary %d, products %d", pl.NetSales, sum.NetSales, prod.Totals.NetSales)
	}
	if pl.GrossProfit == nil || sum.GrossProfit == nil || prod.Totals.GrossProfit == nil ||
		*pl.GrossProfit != *sum.GrossProfit || *pl.GrossProfit != *prod.Totals.GrossProfit {
		t.Fatalf("gross profit: P&L %v, summary %v, products %v", pl.GrossProfit, sum.GrossProfit, prod.Totals.GrossProfit)
	}
	// Fixed by hand: 50.000 - 15.000 refunded = 35.000 net sales. Coffee sold 2 x 6.000, one back: cost 6.000.
	// Coffee net 30.000 - 15.000 = 15.000, minus cost 6.000 = gross profit 9.000. The tea (20.000) has no cost.
	if pl.NetSales != 35000 || pl.Cogs == nil || *pl.Cogs != 6000 || *pl.GrossProfit != 9000 {
		t.Fatalf("P&L %+v cogs %v gross %v", pl, pl.Cogs, pl.GrossProfit)
	}
	if pl.SalesWithoutCost == nil || *pl.SalesWithoutCost != 20000 || pl.LinesWithoutCost != 1 {
		t.Fatalf("sales without cost %v, lines %d", pl.SalesWithoutCost, pl.LinesWithoutCost)
	}
	if *pl.SalesWithoutCost != pl.NetSales-*pl.Cogs-*pl.GrossProfit {
		t.Fatal("net sales - cogs - gross profit must be the sales without a cost")
	}
	if pl.OtherExpenses != 1_250_000 || pl.OtherIncome != 75_000 {
		t.Fatalf("other expenses %d, income %d (the reversed entry must net to zero, 4 Dec is outside)", pl.OtherExpenses, pl.OtherIncome)
	}
	if pl.NetProfit == nil || *pl.NetProfit != 9000-1_250_000+75_000 {
		t.Fatalf("net profit %v", pl.NetProfit)
	}
	if len(pl.Expenses) != 2 || len(pl.Income) != 1 {
		t.Fatalf("breakdown: %+v %+v", pl.Expenses, pl.Income)
	}

	// Without report.view_profit nothing of the profit shows; the figures that are not profit do.
	q.ShowProfit = false
	hidden, err := r.svc.ProfitLoss(r.ctx, w.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	if hidden.Cogs != nil || hidden.GrossProfit != nil || hidden.NetProfit != nil || hidden.SalesWithoutCost != nil ||
		hidden.GrossProfitHidden != api.ProfitHiddenPermission || hidden.NetSales != 35000 || hidden.OtherExpenses != 1_250_000 {
		t.Fatalf("hidden: %+v", hidden)
	}

	// Another business and another range see none of it.
	if o, err := r.svc.ProfitLoss(r.ctx, w.b.biz, api.SalesQuery{From: "2026-12-03", To: "2026-12-03", ShowProfit: true}); err != nil ||
		o.NetSales != 0 || o.OtherExpenses != 0 || o.OtherIncome != 0 {
		t.Fatalf("business B: %+v %v", o, err)
	}

	// The export has the same figures.
	f, err := r.svc.Export(r.ctx, w.a.biz, api.ReportProfitLoss, "csv", api.SalesQuery{From: "2026-12-03", To: "2026-12-03", ShowProfit: true})
	if err != nil || !strings.Contains(string(f.Data), "Laba bersih,"+itoa(*pl.NetProfit)) || f.FileName != "laporan-profit-loss-2026-12-03-2026-12-03.csv" {
		t.Fatalf("export: %v %s %q", err, f.FileName, f.Data)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestFinanceEntriesAreNeverChanged(t *testing.T) {
	r := newFinanceRig(t)
	w := r.w
	rent := r.category(t, w.a.biz, "Sewa")
	e := r.record(t, w.a, rent, 500_000, "2026-12-09")

	// Replay: the same id returns the stored entry; one row, one audit line, one event.
	again, err := r.svc.RecordEntry(r.ctx, w.a.biz, r.actor(w.a), api.EntryInput{ID: e.ID, CategoryID: rent.ID, Amount: 500_000, OccurredOn: "2026-12-09"})
	if err != nil || again.ID != e.ID || again.Note != "uji" {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from finance_entries`); n != 1 {
		t.Fatalf("%d entries after a replay", n)
	}

	// Nothing updates or deletes an entry: not pos_app, not even the owner of the table.
	for _, stmt := range []string{`update finance_entries set amount = 1`, `delete from finance_entries`} {
		err := tenant.New(w.d.App).Tx(r.ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, stmt)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "tidak boleh diubah") {
			t.Fatalf("%s as pos_app: %v", stmt, err)
		}
		tx, berr := w.d.Owner.Begin(r.ctx)
		if berr != nil {
			t.Fatal(berr)
		}
		_, _ = tx.Exec(r.ctx, "select set_config('app.business_id', $1, true)", w.a.biz.String())
		_, err = tx.Exec(r.ctx, stmt)
		_ = tx.Rollback(r.ctx)
		if err == nil || !strings.Contains(err.Error(), "tidak boleh diubah") {
			t.Fatalf("%s as owner: %v", stmt, err)
		}
	}
	// A category is never deleted either.
	err = tenant.New(w.d.App).Tx(r.ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from finance_categories`)
		return err
	})
	if err == nil {
		t.Fatal("a category was deleted")
	}

	// A reversal needs a reason, copies the entry and nets to zero.
	_, err = r.svc.VoidEntry(r.ctx, w.a.biz, r.actor(w.a), e.ID, api.VoidInput{ID: uuid.New(), Reason: "  "})
	problem(t, err, "reason_required")
	vid := uuid.New()
	v, err := r.svc.VoidEntry(r.ctx, w.a.biz, r.actor(w.a), e.ID, api.VoidInput{ID: vid, Reason: "salah jumlah"})
	if err != nil {
		t.Fatal(err)
	}
	if v.VoidsEntryID == nil || *v.VoidsEntryID != e.ID || v.Amount != e.Amount || v.Kind != e.Kind || v.CategoryID != e.CategoryID ||
		v.OccurredOn != e.OccurredOn || v.Note != "salah jumlah" {
		t.Fatalf("reversal %+v of %+v", v, e)
	}
	// The same request again returns the same reversal; another id, a reversal of a reversal: conflict.
	if rep, err := r.svc.VoidEntry(r.ctx, w.a.biz, r.actor(w.a), e.ID, api.VoidInput{ID: vid, Reason: "salah jumlah"}); err != nil || rep.ID != vid {
		t.Fatalf("void replay: %+v %v", rep, err)
	}
	_, err = r.svc.VoidEntry(r.ctx, w.a.biz, r.actor(w.a), e.ID, api.VoidInput{ID: uuid.New(), Reason: "lagi"})
	problem(t, err, "conflict")
	_, err = r.svc.VoidEntry(r.ctx, w.a.biz, r.actor(w.a), vid, api.VoidInput{ID: uuid.New(), Reason: "pembalik"})
	problem(t, err, "conflict")
	_, err = r.svc.VoidEntry(r.ctx, w.a.biz, r.actor(w.a), uuid.New(), api.VoidInput{ID: uuid.New(), Reason: "x"})
	problem(t, err, "not_found")
	// Another business cannot reverse it.
	_, err = r.svc.VoidEntry(r.ctx, w.b.biz, r.actor(w.b), e.ID, api.VoidInput{ID: uuid.New(), Reason: "x"})
	problem(t, err, "not_found")

	pl, err := r.svc.ProfitLoss(r.ctx, w.a.biz, api.SalesQuery{From: "2026-12-09", To: "2026-12-09"})
	if err != nil || pl.OtherExpenses != 0 || len(pl.Expenses) != 1 || pl.Expenses[0].Net != 0 || pl.Expenses[0].EntryCount != 2 {
		t.Fatalf("a reversed entry must net to zero: %+v %v", pl, err)
	}
	page, err := r.svc.Entries(r.ctx, w.a.biz, api.EntryQuery{Range: api.Range{From: "2026-12-09", To: "2026-12-09"}})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("list: %+v %v", page, err)
	}
	var voided, reversal int
	for _, it := range page.Items {
		if it.VoidedByEntryID != nil {
			voided++
		}
		if it.VoidsEntryID != nil {
			reversal++
		}
	}
	if voided != 1 || reversal != 1 {
		t.Fatalf("voided %d, reversal %d", voided, reversal)
	}

	// Audit and events: one recorded entry, one reversal; the replays wrote nothing.
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where action = 'finance.entry_recorded'`); n != 1 {
		t.Fatalf("%d recorded audit lines", n)
	}
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where action = 'finance.entry_voided'`); n != 1 {
		t.Fatalf("%d voided audit lines", n)
	}
	if n := w.count(t, w.a.biz, `select count(*) from outbox_events where type = 'finance.entry_recorded'`); n != 2 {
		t.Fatalf("%d finance.entry_recorded events, want 2 (entry and reversal)", n)
	}
}

func TestFinanceValidation(t *testing.T) {
	r := newFinanceRig(t)
	w := r.w
	rent := r.category(t, w.a.biz, "Sewa")
	in := func(mut func(*api.EntryInput)) error {
		e := api.EntryInput{ID: uuid.New(), CategoryID: rent.ID, Amount: 1000, OccurredOn: "2026-12-10"}
		mut(&e)
		_, err := r.svc.RecordEntry(r.ctx, w.a.biz, r.actor(w.a), e)
		return err
	}
	problem(t, in(func(e *api.EntryInput) { e.Amount = 0 }), "invalid_amount")
	problem(t, in(func(e *api.EntryInput) { e.Amount = -5 }), "invalid_amount")
	problem(t, in(func(e *api.EntryInput) { e.OccurredOn = "2026-12-11" }), "future_date") // tomorrow in Jakarta
	problem(t, in(func(e *api.EntryInput) { e.OccurredOn = "1900-01-01" }), "too_old")
	problem(t, in(func(e *api.EntryInput) { e.OccurredOn = "1999-12-31" }), "too_old")
	problem(t, in(func(e *api.EntryInput) { e.CategoryID = uuid.New() }), "unknown_category")
	problem(t, in(func(e *api.EntryInput) { e.OutletID = &w.b.outlet }), "unknown_outlet") // an outlet of another business
	problem(t, in(func(e *api.EntryInput) { e.Note = strings.Repeat("x", 301) }), "note_too_long")
	if err := in(func(e *api.EntryInput) { e.OccurredOn = "2026-12-10" }); err != nil { // today is allowed
		t.Fatalf("today: %v", err)
	}
	// An archived category takes no new entries (its old ones stay).
	w.exec(t, w.a.biz, `update finance_categories set archived_at = now() where id = $1`, rent.ID)
	problem(t, in(func(e *api.EntryInput) {}), "unknown_category")
}

func TestFinanceOutletScopeAndIsolation(t *testing.T) {
	r := newFinanceRig(t)
	w := r.w
	rent := r.category(t, w.a.biz, "Sewa")
	scoped := api.Actor{MembershipID: uuid.NullUUID{UUID: w.a.elsewhere, Valid: true}, Scope: auth.ScopeOf([]uuid.UUID{w.a.otherOutlet})}
	mk := func(a api.Actor, outlet *uuid.UUID) (api.Entry, error) {
		return r.svc.RecordEntry(r.ctx, w.a.biz, a, api.EntryInput{ID: uuid.New(), OutletID: outlet, CategoryID: rent.ID, Amount: 100, OccurredOn: "2026-12-05"})
	}
	// Business wide: the owner's; main outlet and branch: one each.
	whole, err := mk(r.actor(w.a), nil)
	if err != nil {
		t.Fatal(err)
	}
	main, err := mk(r.actor(w.a), &w.a.outlet)
	if err != nil {
		t.Fatal(err)
	}
	branch, err := mk(r.actor(w.a), &w.a.otherOutlet)
	if err != nil {
		t.Fatal(err)
	}
	// A member limited to the branch: not the whole business, not the main outlet, but the branch.
	if _, err := mk(scoped, nil); err == nil {
		t.Fatal("a scoped member recorded for the whole business")
	}
	if _, err := mk(scoped, &w.a.outlet); err == nil {
		t.Fatal("a scoped member recorded for an outlet out of scope")
	} else {
		problem(t, err, "outlet_out_of_scope")
	}
	if _, err := mk(scoped, &w.a.otherOutlet); err != nil {
		t.Fatalf("branch: %v", err)
	}
	// Reversing: an entry outside the scope does not exist for them.
	for _, id := range []uuid.UUID{whole.ID, main.ID} {
		_, err := r.svc.VoidEntry(r.ctx, w.a.biz, scoped, id, api.VoidInput{ID: uuid.New(), Reason: "x"})
		problem(t, err, "not_found")
	}
	if _, err := r.svc.VoidEntry(r.ctx, w.a.biz, scoped, branch.ID, api.VoidInput{ID: uuid.New(), Reason: "salah"}); err != nil {
		t.Fatalf("void in scope: %v", err)
	}

	count := func(outlets []uuid.UUID) (n int, other int64) {
		rg := api.Range{From: "2026-12-05", To: "2026-12-05"}
		page, err := r.svc.Entries(r.ctx, w.a.biz, api.EntryQuery{Range: rg, Outlets: outlets})
		if err != nil {
			t.Fatal(err)
		}
		pl, err := r.svc.ProfitLoss(r.ctx, w.a.biz, api.SalesQuery{From: rg.From, To: rg.To, Outlets: outlets})
		if err != nil {
			t.Fatal(err)
		}
		return len(page.Items), pl.OtherExpenses
	}
	// Everything: whole + main + branch (+ its entry and two reversal rows) = 5 rows, expenses 100+100+100+100-100 = 300.
	if n, exp := count(nil); n != 5 || exp != 300 {
		t.Fatalf("all outlets: %d rows, expenses %d", n, exp)
	}
	// One outlet: only its rows; the business-wide entry is in the all-outlets view alone.
	if n, exp := count([]uuid.UUID{w.a.outlet}); n != 1 || exp != 100 {
		t.Fatalf("main outlet: %d rows, expenses %d", n, exp)
	}
	if n, exp := count([]uuid.UUID{w.a.otherOutlet}); n != 3 || exp != 100 {
		t.Fatalf("branch: %d rows, expenses %d", n, exp)
	}
	if n, exp := count([]uuid.UUID{}); n != 0 || exp != 0 {
		t.Fatalf("no outlet: %d rows, expenses %d", n, exp)
	}

	// RLS as pos_app: business B sees none of A's rows, and a statement in B's transaction cannot
	// reach A's by id.
	var seen int
	err = tenant.New(w.d.App).ReadTx(r.ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select (select count(*) from finance_entries) + (select count(*) from finance_entries where business_id = $1)`, w.a.biz).Scan(&seen)
	})
	if err != nil || seen != 0 {
		t.Fatalf("business B sees %d of A's entries: %v", seen, err)
	}
	err = tenant.New(w.d.App).Tx(r.ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into finance_entries (id, business_id, kind, category_id, amount, occurred_on) values ($1, $2, 'expense', $3, 5, '2026-12-05')`,
			uuid.New(), w.a.biz, rent.ID)
		return err
	})
	if err == nil {
		t.Fatal("business B wrote an entry for business A")
	}
}

func TestFinanceStockValue(t *testing.T) {
	r := newFinanceRig(t)
	w := r.w
	// Coffee (cost 6.000): 10,5 at the main outlet and 2 at the branch; tea (no cost): 4. A third, archived variant is left out.
	w.exec(t, w.a.biz, `insert into stock_balances (business_id, outlet_id, variant_id, on_hand) values
		($1, $2, $3, 10.5), ($1, $4, $3, 2), ($1, $2, $5, 4)`, w.a.biz, w.a.outlet, w.a.coffee, w.a.otherOutlet, w.a.tea)
	sv, err := r.svc.StockValue(r.ctx, w.a.biz, api.SalesQuery{ShowProfit: true})
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, row := range sv.Rows {
		if row.Value == nil {
			t.Fatalf("row without value: %+v", row)
		}
		sum += *row.Value
	}
	if len(sv.Rows) != 3 || sv.Total == nil || *sv.Total != sum || *sv.Total != 10500*6+2*6000 || sv.VariantsWithoutCost != 1 {
		t.Fatalf("stock value %+v (sum of rows %d)", sv, sum)
	}
	for _, row := range sv.Rows {
		if row.VariantID == w.a.tea && (row.HasCost || *row.Value != 0 || row.Cost != nil) {
			t.Fatalf("tea has no cost and no value: %+v", row)
		}
	}
	// One outlet.
	one, err := r.svc.StockValue(r.ctx, w.a.biz, api.SalesQuery{ShowProfit: true, Outlets: []uuid.UUID{w.a.otherOutlet}})
	if err != nil || len(one.Rows) != 1 || *one.Total != 12000 {
		t.Fatalf("branch: %+v %v", one, err)
	}
	// Without report.view_profit the cost and the value are hidden, the counts are not.
	hid, err := r.svc.StockValue(r.ctx, w.a.biz, api.SalesQuery{})
	if err != nil || hid.Total != nil || len(hid.Rows) != 3 {
		t.Fatalf("hidden: %+v %v", hid, err)
	}
	for _, row := range hid.Rows {
		if row.Cost != nil || row.Value != nil || row.OnHand == "" {
			t.Fatalf("hidden row: %+v", row)
		}
	}
	// A variant that is not tracked, and one that is archived, are not stock.
	w.exec(t, w.a.biz, `update products set track_stock = false where id = (select product_id from product_variants where id = $1)`, w.a.coffee)
	if sv, err := r.svc.StockValue(r.ctx, w.a.biz, api.SalesQuery{ShowProfit: true}); err != nil || len(sv.Rows) != 0 || *sv.Total != 0 {
		t.Fatalf("untracked: %+v %v", sv, err)
	}
	if o, err := r.svc.StockValue(r.ctx, w.b.biz, api.SalesQuery{ShowProfit: true}); err != nil || len(o.Rows) != 0 {
		t.Fatalf("business B: %+v %v", o, err)
	}
	if f, err := r.svc.Export(r.ctx, w.a.biz, api.ReportStockValue, "xlsx", api.SalesQuery{From: "2026-12-10", To: "2026-12-10", ShowProfit: true}); err != nil || len(f.Data) < 100 {
		t.Fatalf("export: %v", err)
	}
}

func TestFinanceEntriesExportAndPaging(t *testing.T) {
	r := newFinanceRig(t)
	w := r.w
	rent := r.category(t, w.a.biz, "Sewa")
	var last api.Entry
	for i := 0; i < 5; i++ {
		last = r.record(t, w.a, rent, int64(1000*(i+1)), "2026-12-0"+string(rune('1'+i)))
	}
	if _, err := r.svc.VoidEntry(r.ctx, w.a.biz, r.actor(w.a), last.ID, api.VoidInput{ID: uuid.New(), Reason: "batal, uji"}); err != nil {
		t.Fatal(err)
	}
	rg := api.Range{From: "2026-12-01", To: "2026-12-31"}
	p1, err := r.svc.Entries(r.ctx, w.a.biz, api.EntryQuery{Range: rg, Limit: 4})
	if err != nil || len(p1.Items) != 4 || p1.NextCursor == "" {
		t.Fatalf("page 1: %+v %v", p1, err)
	}
	p2, err := r.svc.Entries(r.ctx, w.a.biz, api.EntryQuery{Range: rg, Limit: 4, Cursor: p1.NextCursor})
	if err != nil || len(p2.Items) != 2 || p2.NextCursor != "" {
		t.Fatalf("page 2: %+v %v", p2, err)
	}
	seen := map[uuid.UUID]bool{}
	for _, e := range append(p1.Items, p2.Items...) {
		if seen[e.ID] {
			t.Fatalf("entry %s on two pages", e.ID)
		}
		seen[e.ID] = true
	}
	// Newest day first.
	if p1.Items[0].OccurredOn < p1.Items[3].OccurredOn {
		t.Fatalf("order: %+v", p1.Items)
	}
	f, err := r.svc.ExportEntries(r.ctx, w.a.biz, "csv", api.EntryQuery{Range: rg})
	if err != nil {
		t.Fatal(err)
	}
	csv := string(f.Data)
	if f.FileName != "keuangan-2026-12-01-2026-12-31.csv" || !strings.Contains(csv, "Tanggal,Jenis,Kategori") ||
		!strings.Contains(csv, "-5000") || !strings.Contains(csv, "Pembalik") || !strings.Contains(csv, "Dibatalkan") || strings.Count(csv, "\n") != 7 {
		t.Fatalf("csv %q", csv)
	}
	_, err = r.svc.Entries(r.ctx, w.a.biz, api.EntryQuery{Range: api.Range{From: "2026-12-31", To: "2026-12-01"}})
	problem(t, err, "bad_request")
	_, err = r.svc.ExportEntries(r.ctx, w.a.biz, "pdf", api.EntryQuery{Range: rg})
	problem(t, err, "bad_request")
}
