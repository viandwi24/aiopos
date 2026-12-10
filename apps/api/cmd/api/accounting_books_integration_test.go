//go:build integration

package main

// MOD-09: manual entries and their reversal, backfill from the start date only, the database refusing
// an unbalanced or changed entry as pos_app, isolation between businesses, the export, the module off.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/accounting"
	acc "pos/api/internal/modules/accounting/api"
	papi "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

func errCode(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		return e.Code()
	}
	return ""
}

func TestAccountingBackfillStartsAtTheEnableDate(t *testing.T) {
	w := newAccWorld(t)
	ctx := context.Background()
	w.exec(t, w.a.biz, `update accounting_settings set start_at = now() + interval '1 hour' where business_id = $1`, w.a.biz)
	s := w.a.sale()
	s.order["shift_id"] = w.shift
	s.payments[0]["shift_id"] = w.shift
	want(t, w.push(t, w.a, w.cashier, s), syncapi.Applied, "")

	// Delivery has not happened. The module started after the sale: nothing to catch up.
	r, err := w.svc.Backfill(ctx, w.a.biz)
	if err != nil || r.Posted != 0 || r.More {
		t.Fatalf("backfill before the start date: %+v %v", r, err)
	}
	w.exec(t, w.a.biz, `update accounting_settings set start_at = now() - interval '30 days' where business_id = $1`, w.a.biz)
	if r, err = w.svc.Backfill(ctx, w.a.biz); err != nil || r.Posted != 1 || r.More {
		t.Fatalf("backfill: %+v %v", r, err)
	}
	if st, err := w.svc.Settings(ctx, w.a.biz); err != nil || st.BackfilledAt == nil {
		t.Fatalf("settings %+v %v", st, err)
	}
	if r, err = w.svc.Backfill(ctx, w.a.biz); err != nil || r.Posted != 0 {
		t.Fatalf("second backfill: %+v %v", r, err)
	}
	// The event arrives afterwards: the same entry, not a second one.
	w.settle(t)
	if n := w.entries(t, w.a.biz); n != 1 {
		t.Fatalf("%d entries, want 1", n)
	}
	w.balanced(t, w.a.biz)
}

func TestAccountingManualEntriesAndTheLedger(t *testing.T) {
	w := newAccWorld(t)
	ctx := context.Background()
	chart, err := w.svc.Accounts(ctx, w.a.biz, false)
	if err != nil || len(chart) < 15 {
		t.Fatalf("chart %d %v", len(chart), err)
	}
	id := func(code string) uuid.UUID { return w.accountID(t, code) }
	actor := acc.Actor{MembershipID: uuid.NullUUID{UUID: w.owner, Valid: true}}
	today := time.Now().In(w.loc)
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)

	mk := func(lines ...acc.ManualLine) acc.ManualEntry {
		return acc.ManualEntry{ID: uuid.New(), Date: day, Memo: "Saldo awal", Lines: lines}
	}
	for name, e := range map[string]acc.ManualEntry{
		"unbalanced":    mk(acc.ManualLine{AccountID: id(accCash), Debit: 100}, acc.ManualLine{AccountID: id(accEquity), Credit: 99}),
		"both sides":    mk(acc.ManualLine{AccountID: id(accCash), Debit: 100, Credit: 100}, acc.ManualLine{AccountID: id(accEquity), Credit: 0}),
		"one line":      mk(acc.ManualLine{AccountID: id(accCash), Debit: 100}),
		"unknown":       mk(acc.ManualLine{AccountID: uuid.New(), Debit: 100}, acc.ManualLine{AccountID: id(accEquity), Credit: 100}),
		"in the future": {ID: uuid.New(), Date: day.AddDate(0, 0, 3), Memo: "x", Lines: mk(acc.ManualLine{AccountID: id(accCash), Debit: 1}, acc.ManualLine{AccountID: id(accEquity), Credit: 1}).Lines},
	} {
		if _, err := w.svc.CreateManual(ctx, w.a.biz, actor, e); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	if n := w.entries(t, w.a.biz); n != 0 {
		t.Fatalf("%d entries after refusals", n)
	}

	open := mk(acc.ManualLine{AccountID: id(accCash), Debit: 1000000}, acc.ManualLine{AccountID: id(accBank), Debit: 500000},
		acc.ManualLine{AccountID: id(accEquity), Credit: 1500000})
	e, err := w.svc.CreateManual(ctx, w.a.biz, actor, open)
	if err != nil || e.Total != 1500000 || e.Kind != "post" {
		t.Fatalf("manual %+v %v", e, err)
	}
	if again, err := w.svc.CreateManual(ctx, w.a.biz, actor, open); err != nil || again.ID != e.ID || w.entries(t, w.a.biz) != 1 {
		t.Fatalf("resent manual entry: %+v %v", again, err)
	}
	// Money on the books only after the entry; reversed, once.
	l, err := w.svc.Ledger(ctx, w.a.biz, id(accCash), day, day, nil, 50, 0)
	if err != nil || l.Closing != 1000000 || len(l.Lines) != 1 {
		t.Fatalf("ledger %+v %v", l, err)
	}
	rev, err := w.svc.Reverse(ctx, w.a.biz, actor, e.ID)
	if err != nil || rev.Kind != "reversal" || !rev.ReversesID.Valid || rev.ReversesID.UUID != e.ID || rev.Total != e.Total {
		t.Fatalf("reverse %+v %v", rev, err)
	}
	if _, err := w.svc.Reverse(ctx, w.a.biz, actor, e.ID); errCode(err) != "already_reversed" {
		t.Fatalf("second reversal: %v", err)
	}
	if _, err := w.svc.Reverse(ctx, w.a.biz, actor, rev.ID); errCode(err) != "is_reversal" {
		t.Fatalf("reversing a reversal: %v", err)
	}
	if l, err = w.svc.Ledger(ctx, w.a.biz, id(accCash), day, day, nil, 50, 0); err != nil || l.Closing != 0 || len(l.Lines) != 2 {
		t.Fatalf("ledger after reversal %+v %v", l, err)
	}
	// The chart: codes are unique, a system account cannot be archived, an owner account can.
	if _, err := w.svc.CreateAccount(ctx, w.a.biz, acc.NewAccount{ID: uuid.New(), Code: accCash, Name: "Dobel", Type: "asset"}); errCode(err) != "account_code_taken" {
		t.Fatalf("dup code: %v", err)
	}
	mine, err := w.svc.CreateAccount(ctx, w.a.biz, acc.NewAccount{ID: uuid.New(), Code: "6-2000", Name: "Beban listrik", Type: "expense"})
	if err != nil || mine.SystemKey != "" {
		t.Fatalf("new account %+v %v", mine, err)
	}
	yes := true
	if _, err := w.svc.UpdateAccount(ctx, w.a.biz, id(accCash), acc.AccountPatch{Archived: &yes}); errCode(err) != "system_account" {
		t.Fatalf("archive system account: %v", err)
	}
	if a, err := w.svc.UpdateAccount(ctx, w.a.biz, mine.ID, acc.AccountPatch{Archived: &yes}); err != nil || !a.Archived {
		t.Fatalf("archive %+v %v", a, err)
	}
	w.balanced(t, w.a.biz)

	// Export: a file with the numbers, CSV and Excel.
	for _, f := range []string{"csv", "xlsx"} {
		for _, rep := range []string{"accounts", "journal", "ledger", "profit-loss", "balance-sheet"} {
			q := acc.ExportQuery{Report: rep, Format: f, From: day, To: day, AsOf: day}
			if rep == "ledger" {
				cash := id(accCash)
				q.AccountID = &cash
			}
			file, err := w.svc.Export(ctx, w.a.biz, q)
			if err != nil || len(file.Data) == 0 || file.FileName == "" {
				t.Fatalf("export %s/%s: %v", rep, f, err)
			}
		}
	}
}

func TestAccountingIsolationAndTheDatabaseRules(t *testing.T) {
	w := newAccWorld(t)
	ctx := context.Background()
	actor := acc.Actor{MembershipID: uuid.NullUUID{UUID: w.owner, Valid: true}}
	if _, err := w.svc.Accounts(ctx, w.a.biz, false); err != nil { // the first call seeds the chart
		t.Fatal(err)
	}
	e, err := w.svc.CreateManual(ctx, w.a.biz, actor, acc.ManualEntry{ID: uuid.New(), Date: time.Now().UTC(), Memo: "x", Lines: []acc.ManualLine{
		{AccountID: w.accountID(t, accCash), Debit: 5000}, {AccountID: w.accountID(t, accEquity), Credit: 5000}}})
	if err != nil {
		t.Fatal(err)
	}
	pool := tenant.New(w.d.App)

	t.Run("another business sees nothing", func(t *testing.T) {
		pg, err := w.svc.Journal(ctx, w.b.biz, acc.JournalFilter{From: time.Now().AddDate(0, 0, -3), To: time.Now().AddDate(0, 0, 1), Limit: 50})
		if err != nil || pg.Total != 0 || len(pg.Items) != 0 {
			t.Fatalf("business B journal %+v %v", pg, err)
		}
		if _, err := w.svc.Reverse(ctx, w.b.biz, actor, e.ID); errCode(err) != "not_found" {
			t.Fatalf("B reverses A's entry: %v", err)
		}
		if _, err := w.svc.Ledger(ctx, w.b.biz, w.accountID(t, accCash), time.Now().AddDate(0, 0, -1), time.Now(), nil, 10, 0); errCode(err) != "not_found" {
			t.Fatalf("B reads A's account: %v", err)
		}
		for _, tbl := range []string{"accounting_entries", "accounting_lines", "accounting_accounts", "accounting_settings"} {
			var n int
			if err := pool.Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx, `select count(*) from `+tbl+` where business_id = $1`, w.a.biz).Scan(&n)
			}); err != nil || n != 0 {
				t.Fatalf("%s: B sees %d rows of A (%v)", tbl, n, err)
			}
		}
		// And cannot write into A.
		err = pool.Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `insert into accounting_accounts (id, business_id, code, name, type) values ($1, $2, 'X', 'x', 'asset')`, uuid.New(), w.a.biz)
			return err
		})
		if err == nil {
			t.Fatal("B wrote an account into A")
		}
	})

	t.Run("an entry is never changed or deleted", func(t *testing.T) {
		for _, q := range []string{
			`update accounting_entries set memo = 'lain' where id = $1`,
			`delete from accounting_entries where id = $1`,
			`update accounting_lines set debit = debit + 1 where entry_id = $1`,
			`delete from accounting_lines where entry_id = $1`,
		} {
			err := pool.Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, q, e.ID)
				return err
			})
			if err == nil {
				t.Fatalf("allowed: %s", q)
			}
		}
	})

	t.Run("the database refuses an unbalanced entry", func(t *testing.T) {
		entry := uuid.New()
		err := pool.Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `insert into accounting_entries (id, business_id, entry_date, occurred_at, source_type, source_id, kind)
				values ($1, $2, current_date, now(), 'manual', $1, 'post')`, entry, w.a.biz); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `insert into accounting_lines (id, business_id, entry_id, line_no, account_id, debit, credit)
				values (gen_random_uuid(), $1, $2, 1, $3, 100, 0), (gen_random_uuid(), $1, $2, 2, $4, 0, 90)`,
				w.a.biz, entry, w.accountID(t, accCash), w.accountID(t, accEquity))
			return err
		})
		if err == nil {
			t.Fatal("an entry with debit 100 and credit 90 was committed")
		}
		if n := w.count(t, w.a.biz, `select count(*) from accounting_entries where id = $1`, entry); n != 0 {
			t.Fatal("the unbalanced entry is stored")
		}
		// An entry with no line at all is refused too.
		err = pool.Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `insert into accounting_entries (id, business_id, entry_date, occurred_at, source_type, source_id, kind)
				values ($1, $2, current_date, now(), 'manual', $1, 'post')`, uuid.New(), w.a.biz)
			return err
		})
		if err == nil {
			t.Fatal("an entry without lines was committed")
		}
	})
}

func TestAccountingModuleOff(t *testing.T) {
	w := newAccWorld(t)
	ctx := context.Background()
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, acc.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Accounts(ctx, w.a.biz, false); errCode(err) != "module_not_active" {
		t.Fatalf("accounts while off: %v", err)
	}
	if _, err := w.svc.Backfill(ctx, w.a.biz); errCode(err) != "module_not_active" {
		t.Fatalf("backfill while off: %v", err)
	}
}

// Purchasing (MOD-07) into the books: goods received put stock against the supplier's debt, paying the
// bill clears the debt from the cash or the bank.
func TestAccountingJournalsPurchasing(t *testing.T) {
	p := newPurchasingWorld(t)
	ctx := context.Background()
	biz := p.a.biz
	p.exec(t, biz, `insert into accounting_settings (business_id, start_at) values ($1, now() - interval '30 days')`, biz)
	acct := accounting.NewService(tenant.New(p.d.App), p.found.Modules, nil)
	if _, err := acct.Accounts(ctx, biz, false); err != nil { // seeds the chart
		t.Fatal(err)
	}
	code := func(c string) uuid.UUID {
		var id uuid.UUID
		if err := p.d.Owner.QueryRow(ctx, `select id from accounting_accounts where business_id = $1 and code = $2`, biz, c).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	netOf := func(src string, id uuid.UUID) map[string]int64 {
		rows, err := p.d.Owner.Query(ctx, `select a.code, sum(l.debit - l.credit)::bigint from accounting_entries e
			join accounting_lines l on l.business_id = e.business_id and l.entry_id = e.id
			join accounting_accounts a on a.business_id = l.business_id and a.id = l.account_id
			where e.business_id = $1 and e.source_type = $2 and e.source_id = $3 group by a.code`, biz, src, id)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]int64{}
		for rows.Next() {
			var c string
			var v int64
			if err := rows.Scan(&c, &v); err != nil {
				t.Fatal(err)
			}
			out[c] = v
		}
		return out
	}

	o := p.ordered(t, false)
	receipt := uuid.New()
	if _, err := p.receive(t, o, receipt, papi.ReceiveInput{Lines: []papi.ReceiveLine{
		{OrderLineID: lineOf(o, papi.KindVariant, p.a.coffee).ID, Qty: "10"},
		{OrderLineID: lineOf(o, papi.KindVariant, p.a.tea).ID, Qty: "4.5"}}}); err != nil {
		t.Fatal(err)
	}
	settle(t, p.found, p.d.Owner, p.a.biz, p.b.biz)
	var total int64
	var bill uuid.UUID
	if err := p.d.Owner.QueryRow(ctx, `select id, amount from supplier_bills where business_id = $1 and receipt_id = $2`, biz, receipt).Scan(&bill, &total); err != nil {
		t.Fatal(err)
	}
	// 10 x 5.000 and 4.5 x 8.333 (37.498,5 rounded up on the line): the bill's own total is the truth.
	if total <= 50000 {
		t.Fatalf("bill total %d", total)
	}
	got := netOf("purchase_receipt", receipt)
	if len(got) != 2 || got[accInv] != total || got[accPayable] != -total {
		t.Fatalf("receipt entry %v, bill %d", got, total)
	}

	paid := uuid.New()
	if _, err := p.svc.Pay(ctx, biz, bill, papi.PaymentInput{ID: paid, Amount: 20000, Method: "cash"}, nil, papi.Actor{}); err != nil {
		t.Fatal(err)
	}
	bank := uuid.New()
	if _, err := p.svc.Pay(ctx, biz, bill, papi.PaymentInput{ID: bank, Amount: 10000, Method: "transfer"}, nil, papi.Actor{}); err != nil {
		t.Fatal(err)
	}
	settle(t, p.found, p.d.Owner, p.a.biz, p.b.biz)
	if got := netOf("supplier_payment", paid); len(got) != 2 || got[accPayable] != 20000 || got[accCash] != -20000 {
		t.Fatalf("cash payment entry %v", got)
	}
	if got := netOf("supplier_payment", bank); len(got) != 2 || got[accPayable] != 10000 || got[accBank] != -10000 {
		t.Fatalf("transfer payment entry %v", got)
	}

	// The debt on the books is what the bill still owes; a resent event adds nothing.
	l, err := acct.Ledger(ctx, biz, code(accPayable), time.Now().AddDate(0, 0, -2), time.Now().AddDate(0, 0, 2), nil, 50, 0)
	if err != nil || l.Closing != total-30000 {
		t.Fatalf("payable closing %d, want %d (%v)", l.Closing, total-30000, err)
	}
	var n0 int
	_ = p.d.Owner.QueryRow(ctx, `select count(*) from accounting_entries where business_id = $1`, biz).Scan(&n0)
	raw, _ := json.Marshal(map[string]any{"receipt_id": receipt})
	mod := accounting.Module()
	if err := tenant.New(p.d.App).Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		return mod.Subscriptions[0].Handle(ctx, tx, events.Event{ID: uuid.New(), Type: "purchase.received", BusinessID: biz, OccurredAt: time.Now(), Payload: raw})
	}); err != nil {
		t.Fatal(err)
	}
	if n := p.count(t, biz, `select count(*) from accounting_entries where business_id = $1`, biz); n != n0 || n0 != 3 {
		t.Fatalf("%d entries after redelivery (had %d), want 3", n, n0)
	}
	if n := p.count(t, biz, `select count(*) from (select entry_id from accounting_lines where business_id = $1 group by entry_id having sum(debit) <> sum(credit)) x`, biz); n != 0 {
		t.Fatalf("%d unbalanced entries", n)
	}
}

// A refund of a sale from before the module started books nothing: there is no sale to match (m6).
func TestAccountingRefundOfAPreStartSaleIsLeftOut(t *testing.T) {
	w := newAccWorld(t)
	w.exec(t, w.a.biz, `update accounting_settings set start_at = now() - interval '1 hour' where business_id = $1`, w.a.biz)
	mixed := w.mixedSale(t, w.shift, time.Now().Add(-3*time.Hour))
	coffee := mixed.lines[0]["id"].(uuid.UUID)
	body := refundBody(mixed.id(), w.shift, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("cash", 16650))
	want(t, w.send(t, "refund.create", w.cashier, w.supervisor, body), syncapi.Applied, "")
	w.settle(t)
	if n := w.entries(t, w.a.biz); n != 0 {
		t.Fatalf("%d entries for a sale and a refund from before the start", n)
	}
	if r, err := w.svc.Backfill(context.Background(), w.a.biz); err != nil || r.Posted != 0 || r.More {
		t.Fatalf("backfill %+v %v", r, err)
	}
}

// A person reversing an entry and the void event of the same order race: one reversal, no error (m8).
func TestAccountingReversalRace(t *testing.T) {
	w := newAccWorld(t)
	ctx := context.Background()
	s := w.a.sale()
	s.order["shift_id"] = w.shift
	s.payments[0]["shift_id"] = w.shift
	want(t, w.push(t, w.a, w.cashier, s), syncapi.Applied, "")
	w.settle(t)
	var sale uuid.UUID
	if err := w.d.Owner.QueryRow(ctx, `select id from accounting_entries where business_id = $1 and source_id = $2 and kind = 'post'`, w.a.biz, s.id()).Scan(&sale); err != nil {
		t.Fatal(err)
	}
	actor := acc.Actor{MembershipID: uuid.NullUUID{UUID: w.owner, Valid: true}}
	errs := make(chan error, 2)
	go func() { _, err := w.svc.Reverse(ctx, w.a.biz, actor, sale); errs <- err }()
	go func() {
		raw, _ := json.Marshal(map[string]any{"order_id": s.id()})
		mod := accounting.Module()
		errs <- tenant.New(w.d.App).Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			return mod.Subscriptions[0].Handle(ctx, tx, events.Event{ID: uuid.New(), Type: "order.voided", BusinessID: w.a.biz, OccurredAt: time.Now(), Payload: raw})
		})
	}()
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil && errCode(err) != "already_reversed" {
			t.Fatalf("unhandled error from the race: %v", err)
		}
	}
	if n := w.count(t, w.a.biz, `select count(*) from accounting_entries where business_id = $1 and kind = 'reversal'`, w.a.biz); n != 1 {
		t.Fatalf("%d reversals, want 1", n)
	}
	w.balanced(t, w.a.biz)
}

// The database refuses a two-sided line and a line added to an entry of an earlier transaction (m5).
func TestAccountingLineRules(t *testing.T) {
	w := newAccWorld(t)
	ctx := context.Background()
	actor := acc.Actor{MembershipID: uuid.NullUUID{UUID: w.owner, Valid: true}}
	if _, err := w.svc.Accounts(ctx, w.a.biz, false); err != nil {
		t.Fatal(err)
	}
	cash, eq := w.accountID(t, accCash), w.accountID(t, accEquity)
	e, err := w.svc.CreateManual(ctx, w.a.biz, actor, acc.ManualEntry{ID: uuid.New(), Date: time.Now().UTC(), Memo: "x",
		Lines: []acc.ManualLine{{AccountID: cash, Debit: 100}, {AccountID: eq, Credit: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	pool := tenant.New(w.d.App)
	try := func(name, q string, args ...any) {
		err := pool.Tx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, q, args...)
			return err
		})
		if err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	try("a line that is debit and credit", `insert into accounting_lines (id, business_id, entry_id, line_no, account_id, debit, credit)
		values (gen_random_uuid(), $1, $2, 9, $3, 5, 5)`, w.a.biz, e.ID, cash)
	try("a pair of lines added to an old entry", `insert into accounting_lines (id, business_id, entry_id, line_no, account_id, debit, credit)
		values (gen_random_uuid(), $1, $2, 8, $3, 5, 0), (gen_random_uuid(), $1, $2, 9, $4, 0, 5)`, w.a.biz, e.ID, cash, eq)
	w.balanced(t, w.a.biz)
}

// Purchasing fixes of review wave 8 (m7, m10, m11, m14).
func TestPurchasingReceiptGuards(t *testing.T) {
	p := newPurchasingWorld(t)
	ctx := context.Background()
	biz := p.a.biz
	o := p.ordered(t, false)
	coffee, tea := lineOf(o, papi.KindVariant, p.a.coffee), lineOf(o, papi.KindVariant, p.a.tea)
	first := papi.ReceiveInput{Lines: []papi.ReceiveLine{{OrderLineID: coffee.ID, Qty: "4"}}}
	r1 := uuid.New()
	if _, err := p.receive(t, o, r1, first); err != nil {
		t.Fatal(err)
	}
	// m11: the same body is a resend; another quantity, line or price under the same id is refused.
	if _, err := p.receive(t, o, r1, first); err != nil {
		t.Fatalf("resend: %v", err)
	}
	other := []papi.ReceiveInput{
		{Lines: []papi.ReceiveLine{{OrderLineID: coffee.ID, Qty: "5"}}},
		{Lines: []papi.ReceiveLine{{OrderLineID: coffee.ID, Qty: "4"}, {OrderLineID: tea.ID, Qty: "1"}}},
		{Lines: []papi.ReceiveLine{{OrderLineID: tea.ID, Qty: "4"}}},
	}
	for i, in := range other {
		if _, err := p.receive(t, o, r1, in); errCode(err) != "receipt_id_taken" {
			t.Fatalf("resend with other body #%d: %v", i, err)
		}
	}
	// m14: a count of the shelf is open: goods wait until it is finished.
	count := uuid.New()
	if _, err := stock.New(tenant.New(p.d.App)).StartCount(ctx, biz, count, p.a.outlet, "", stockapi.Actor{MembershipID: uuid.NullUUID{UUID: p.a.cashier, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.receive(t, o, uuid.New(), papi.ReceiveInput{Lines: []papi.ReceiveLine{{OrderLineID: tea.ID, Qty: "1"}}}); errCode(err) != "count_in_progress" {
		t.Fatalf("receipt during a count: %v", err)
	}
	if _, err := stock.New(tenant.New(p.d.App)).CancelCount(ctx, biz, count, nil, stockapi.Actor{MembershipID: uuid.NullUUID{UUID: p.a.cashier, Valid: true}}); err != nil {
		t.Fatal(err)
	}
	// m11: an archived variant can still receive what was ordered.
	p.exec(t, biz, `update product_variants set archived_at = now() where id = $1`, p.a.tea)
	r2 := uuid.New()
	if _, err := p.receive(t, o, r2, papi.ReceiveInput{Lines: []papi.ReceiveLine{{OrderLineID: tea.ID, Qty: "1"}}}); err != nil {
		t.Fatalf("receipt into an archived variant: %v", err)
	}
	// m7: a payment is dated between the bill and now.
	var bill uuid.UUID
	if err := p.d.Owner.QueryRow(ctx, `select id from supplier_bills where business_id = $1 and receipt_id = $2`, biz, r1).Scan(&bill); err != nil {
		t.Fatal(err)
	}
	for name, at := range map[string]time.Time{"future": time.Now().Add(48 * time.Hour), "before the bill": time.Now().AddDate(-1, 0, 0)} {
		at := at
		if _, err := p.svc.Pay(ctx, biz, bill, papi.PaymentInput{ID: uuid.New(), Amount: 1000, Method: "cash", PaidAt: &at}, nil, papi.Actor{}); errCode(err) != "invalid_payment" {
			t.Fatalf("payment dated %s: %v", name, err)
		}
	}
	if _, err := p.svc.Pay(ctx, biz, bill, papi.PaymentInput{ID: uuid.New(), Amount: 1000, Method: "cash"}, nil, papi.Actor{}); err != nil {
		t.Fatal(err)
	}
}
