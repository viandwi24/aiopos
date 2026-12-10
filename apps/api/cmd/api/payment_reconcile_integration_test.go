//go:build integration

package main

// PKG-03: settlement import (CSV and the mock providers' own settlement), idempotency, the five match
// statuses, the settlement report, notes that settle a difference, export and tenant isolation.
// Real Postgres as pos_app.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	paymentsapi "pos/api/internal/core/payments/api"
	"pos/api/internal/platform/tenant"
)

func csvLine(ref string, paid time.Time, date string, gross, fee, net int64) string {
	return fmt.Sprintf("%s,%s,%s,%d,%d,%d\n", ref, paid.UTC().Format(time.RFC3339), date, gross, fee, net)
}

const csvHead = "provider_ref,paid_at,settlement_date,gross,fee,net\n"

func (r *routingWorld) pay(t *testing.T, sh tenantShop, it paymentsapi.Intent, amount *int64, fee *int64) paymentsapi.Intent {
	t.Helper()
	got, err := r.svc.SimulateWithFee(context.Background(), sh.biz, it.ID, "paid", amount, fee)
	if err != nil || got.Status != "captured" {
		t.Fatalf("pay %s: %+v %v", it.ID, got, err)
	}
	return got
}

func (r *routingWorld) statuses(t *testing.T, sh tenantShop, q paymentsapi.ReconQuery) map[string]string {
	t.Helper()
	page, err := r.svc.Reconcile(context.Background(), sh.biz, q)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	out := map[string]string{}
	for _, row := range page.Items {
		out[row.ProviderRef] = row.Status
	}
	return out
}

func TestSettlementImportMatchAndNotes(t *testing.T) {
	r := newRouting(t)
	ctx := context.Background()

	i1 := r.create2(t, r.a, 10000)
	i2 := r.create2(t, r.a, 20000)
	i3 := r.create2(t, r.a, 30000)
	i4 := r.create2(t, r.a, 40000)
	_ = r.create2(t, r.a, 50000) // never paid: not part of the match
	fee := int64(700)
	i4 = r.pay(t, r.a, i4, nil, nil)
	r.clock.add(time.Minute)
	i1 = r.pay(t, r.a, i1, nil, &fee)
	r.clock.add(time.Minute)
	i2 = r.pay(t, r.a, i2, nil, nil)
	r.clock.add(time.Minute)
	i3 = r.pay(t, r.a, i3, nil, nil)

	// Nothing imported yet: every captured payment waits for a settlement.
	st := r.statuses(t, r.a, paymentsapi.ReconQuery{})
	if len(st) != 4 || st[i1.ProviderRef] != "unsettled" || st[i4.ProviderRef] != "unsettled" {
		t.Fatalf("before import: %v", st)
	}

	day := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	file := csvHead +
		csvLine(i1.ProviderRef, *i1.CapturedAt, day, 10000, 700, 9300) +
		csvLine(i3.ProviderRef, *i3.CapturedAt, day, 29000, 0, 29000) + // 1.000 less than the POS took
		csvLine("MOCK-EXTRA", i1.CapturedAt.Add(30*time.Second), day, 55000, 1000, 54000)
	imp := paymentsapi.SettlementImport{ProviderCode: "mock", Data: []byte(file)}

	// A line whose net is not gross minus fee refuses the whole file and stores nothing.
	bad := csvHead + csvLine("MOCK-BAD", *i1.CapturedAt, day, 10000, 700, 9000)
	if _, err := r.svc.ImportCSV(ctx, r.a.biz, paymentsapi.SettlementImport{ProviderCode: "mock", Data: []byte(bad)}, r.by); !sameCode(err, paymentsapi.ErrSettlementInvalid) || !strings.Contains(err.Error(), "Baris 2") {
		t.Fatalf("net mismatch: %v", err)
	}
	for name, data := range map[string]string{
		"no header":  "x,y\n1,2\n",
		"bad date":   csvHead + "A,2026-12-08T10:00:00Z,08/12/2026,100,0,100\n",
		"float":      csvHead + "A,2026-12-08T10:00:00Z,2026-12-09,100.5,0,100.5\n",
		"zero gross": csvHead + "A,2026-12-08T10:00:00Z,2026-12-09,0,0,0\n",
		"empty":      csvHead,
		"ancient":    csvHead + "A,2020-01-08T10:00:00Z,2026-12-09,100,0,100\n",
		"future":     csvHead + "A," + time.Now().AddDate(0, 0, 10).UTC().Format(time.RFC3339) + ",2026-12-09,100,0,100\n",
		"wide span": csvHead + csvLine("W1", time.Now().AddDate(0, 0, -300), day, 100, 0, 100) +
			csvLine("W2", time.Now().AddDate(0, 0, -2), day, 100, 0, 100),
	} {
		if _, err := r.svc.ImportCSV(ctx, r.a.biz, paymentsapi.SettlementImport{ProviderCode: "mock", Data: []byte(data)}, r.by); !sameCode(err, paymentsapi.ErrSettlementInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := r.svc.ImportCSV(ctx, r.a.biz, paymentsapi.SettlementImport{ProviderCode: "nope", Data: []byte(file)}, r.by); !sameCode(err, paymentsapi.ErrSettlementInvalid) {
		t.Fatalf("unknown provider: %v", err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from payment_settlement_lines`); n != 0 {
		t.Fatalf("a refused file stored %d lines", n)
	}

	res, err := r.svc.ImportCSV(ctx, r.a.biz, imp, r.by)
	if err != nil || res.Inserted != 3 || res.Duplicates != 0 || res.BatchID == nil || len(res.Conflicts) != 0 {
		t.Fatalf("import: %+v %v", res, err)
	}
	// The same file again: nothing new, no new batch. Other numbers for a stored ref are a conflict, not an overwrite.
	res, err = r.svc.ImportCSV(ctx, r.a.biz, imp, r.by)
	if err != nil || res.Inserted != 0 || res.Duplicates != 3 || res.BatchID != nil {
		t.Fatalf("re-import: %+v %v", res, err)
	}
	changed := csvHead + csvLine(i1.ProviderRef, *i1.CapturedAt, day, 10000, 650, 9350)
	res, err = r.svc.ImportCSV(ctx, r.a.biz, paymentsapi.SettlementImport{ProviderCode: "mock", Data: []byte(changed)}, r.by)
	if err != nil || res.Inserted != 0 || len(res.Conflicts) != 1 || res.Conflicts[0] != i1.ProviderRef {
		t.Fatalf("conflict: %+v %v", res, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from payment_settlement_lines`); n != 3 {
		t.Fatalf("lines = %d", n)
	}
	if n := r.count(t, r.a.biz, `select count(*) from payment_settlement_batches`); n != 1 {
		t.Fatalf("batches = %d", n)
	}
	if n := r.count(t, r.a.biz, `select count(*) from payment_settlement_lines where provider_ref = $1 and fee = 700`, i1.ProviderRef); n != 1 {
		t.Fatal("a stored line was overwritten")
	}

	// The five statuses.
	st = r.statuses(t, r.a, paymentsapi.ReconQuery{})
	want := map[string]string{i1.ProviderRef: "matched", i3.ProviderRef: "amount_mismatch", "MOCK-EXTRA": "missing_in_pos",
		i2.ProviderRef: "missing_in_provider", i4.ProviderRef: "unsettled"}
	if fmt.Sprint(st) != fmt.Sprint(want) {
		t.Fatalf("statuses:\n got %v\nwant %v", st, want)
	}
	page, err := r.svc.Reconcile(ctx, r.a.biz, paymentsapi.ReconQuery{})
	if err != nil || page.Total != 5 || len(page.Summary) != 5 {
		t.Fatalf("page: %+v %v", page, err)
	}
	for _, row := range page.Items {
		switch row.ProviderRef {
		case i3.ProviderRef:
			if row.POSAmount == nil || *row.POSAmount != 30000 || *row.ProviderGross != 29000 || row.IntentID == nil || *row.IntentID != i3.ID {
				t.Fatalf("mismatch row: %+v", row)
			}
		case "MOCK-EXTRA":
			if row.POSAmount != nil || row.IntentID != nil || *row.ProviderFee != 1000 || *row.ProviderNet != 54000 {
				t.Fatalf("missing in POS row: %+v", row)
			}
		case i1.ProviderRef:
			if *row.ProviderFee != 700 || *row.ProviderNet != 9300 || row.SettlementDate == nil || row.SettlementDate.Format(time.DateOnly) != day {
				t.Fatalf("matched row: %+v", row)
			}
		}
	}

	// Filters: status, provider, a day range, paging.
	only := r.statuses(t, r.a, paymentsapi.ReconQuery{Status: "amount_mismatch"})
	if len(only) != 1 || only[i3.ProviderRef] != "amount_mismatch" {
		t.Fatalf("status filter: %v", only)
	}
	if got := r.statuses(t, r.a, paymentsapi.ReconQuery{ProviderCode: "mock2"}); len(got) != 0 {
		t.Fatalf("provider filter: %v", got)
	}
	today := time.Now().UTC()
	d := func(off int) *time.Time {
		v := time.Date(today.Year(), today.Month(), today.Day()+off, 0, 0, 0, 0, time.UTC)
		return &v
	}
	if got := r.statuses(t, r.a, paymentsapi.ReconQuery{From: d(-1), To: d(1)}); len(got) != 5 {
		t.Fatalf("day range: %v", got)
	}
	if got := r.statuses(t, r.a, paymentsapi.ReconQuery{From: d(-30), To: d(-20)}); len(got) != 0 {
		t.Fatalf("old range: %v", got)
	}
	if _, err := r.svc.Reconcile(ctx, r.a.biz, paymentsapi.ReconQuery{Status: "weird"}); err == nil {
		t.Fatal("unknown status accepted")
	}
	p1, _ := r.svc.Reconcile(ctx, r.a.biz, paymentsapi.ReconQuery{Limit: 2})
	p2, _ := r.svc.Reconcile(ctx, r.a.biz, paymentsapi.ReconQuery{Limit: 2, Offset: 2})
	if len(p1.Items) != 2 || len(p2.Items) != 2 || p1.Total != 5 || p1.Items[0].ProviderRef == p2.Items[0].ProviderRef {
		t.Fatalf("paging: %d %d %d", len(p1.Items), len(p2.Items), p1.Total)
	}

	// The settlement report: expected (POS) against received (provider) per settlement date.
	rep, err := r.svc.Report(ctx, r.a.biz, "", nil, nil)
	if err != nil || len(rep.Days) != 1 {
		t.Fatalf("report: %+v %v", rep, err)
	}
	dd := rep.Days[0]
	if dd.Count != 3 || dd.Gross != 94000 || dd.Fee != 1700 || dd.Net != 92300 || dd.POSAmount != 40000 || dd.Difference != 94000-40000 ||
		dd.Matched != 1 || dd.AmountMismatch != 1 || dd.MissingInPOS != 1 {
		t.Fatalf("report day: %+v", dd)
	}
	open := map[string]int64{}
	for _, o := range rep.Open {
		open[o.Status] = o.Amount
	}
	if len(open) != 2 || open["unsettled"] != 40000 || open["missing_in_provider"] != 20000 {
		t.Fatalf("report open: %+v", rep.Open)
	}
	if empty, _ := r.svc.Report(ctx, r.a.biz, "", d(10), d(12)); len(empty.Days) != 0 {
		t.Fatalf("report outside the range: %+v", empty.Days)
	}

	// A note settles a difference and changes no payment, intent or line.
	snapshot := func() string {
		var s string
		if err := r.d.Owner.QueryRow(ctx, `select (select count(*)||'/'||coalesce(sum(captured_amount),0)||'/'||string_agg(status, ',' order by id) from payment_intents where business_id = $1)
			|| ' ' || (select count(*) from payments where business_id = $1) || ' ' || (select count(*)||'/'||sum(gross) from payment_settlement_lines where business_id = $1)`, r.a.biz).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()
	n, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ProviderCode: "mock", ProviderRef: "MOCK-EXTRA", Note: "Pelanggan dari cabang lain; dicek besok"}, r.by)
	if err != nil || n.Status != "missing_in_pos" {
		t.Fatalf("note: %+v %v", n, err)
	}
	if _, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ProviderCode: "mock", ProviderRef: i3.ProviderRef, Note: "Selisih biaya admin", IntentID: &i3.ID}, r.by); err != nil {
		t.Fatalf("linked note: %v", err)
	}
	if _, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ProviderCode: "mock", ProviderRef: i3.ProviderRef, Note: "Sudah ditagih ke penyedia"}, r.by); err != nil {
		t.Fatal(err)
	}
	bogus := uuid.New()
	for name, in := range map[string]paymentsapi.NoteInput{
		"unknown ref":  {ProviderCode: "mock", ProviderRef: "NOPE", Note: "x"},
		"bad link":     {ProviderCode: "mock", ProviderRef: i3.ProviderRef, Note: "x", IntentID: &bogus},
		"bad payment":  {ProviderCode: "mock", ProviderRef: i3.ProviderRef, Note: "x", PaymentID: &bogus},
		"empty note":   {ProviderCode: "mock", ProviderRef: i3.ProviderRef, Note: "  "},
		"long note":    {ProviderCode: "mock", ProviderRef: i3.ProviderRef, Note: strings.Repeat("a", 201)},
		"other tenant": {ProviderCode: "mock", ProviderRef: i3.ProviderRef, Note: "x", OrderID: &bogus},
	} {
		if _, err := r.svc.AddNote(ctx, r.a.biz, in, r.by); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	// A note names only what its row holds: another transaction's intent is refused, even a real one.
	if _, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ProviderCode: "mock", ProviderRef: i3.ProviderRef, Note: "x", IntentID: &i1.ID}, r.by); !sameCode(err, paymentsapi.ErrReconLinkInvalid) {
		t.Fatalf("note linked to another row's intent: %v", err)
	}
	if _, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ProviderCode: "mock", ProviderRef: "MOCK-EXTRA", Note: "x", IntentID: &i1.ID}, r.by); !sameCode(err, paymentsapi.ErrReconLinkInvalid) {
		t.Fatalf("a row with no intent takes no intent link: %v", err)
	}
	// A retry with the same id gets the first note back; the same id with other words is a conflict.
	nid := uuid.Must(uuid.NewV7())
	first, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ID: nid, ProviderCode: "mock", ProviderRef: "MOCK-EXTRA", Note: "dicek"}, r.by)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ID: nid, ProviderCode: "mock", ProviderRef: "MOCK-EXTRA", Note: "dicek"}, r.by); err != nil || again.ID != first.ID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	if _, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ID: nid, ProviderCode: "mock", ProviderRef: "MOCK-EXTRA", Note: "lain"}, r.by); err == nil {
		t.Fatal("same id, other note accepted")
	}
	if _, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ProviderCode: "mock", ProviderRef: "MOCK-EXTRA", Note: "x"}, paymentsapi.Actor{}); !sameCode(err, paymentsapi.ErrReconActorRequired) {
		t.Fatalf("no membership: %v", err)
	}
	if after := snapshot(); after != before {
		t.Fatalf("a note changed money records:\n%s\n%s", before, after)
	}
	page, _ = r.svc.Reconcile(ctx, r.a.biz, paymentsapi.ReconQuery{})
	for _, row := range page.Items {
		switch row.ProviderRef {
		case i3.ProviderRef:
			if row.NoteCount != 2 || row.LastNote != "Sudah ditagih ke penyedia" || row.LastNoteAt == nil {
				t.Fatalf("notes of the mismatch: %+v", row)
			}
		case i2.ProviderRef:
			if row.NoteCount != 0 || row.LastNote != "" || row.LastNoteAt != nil {
				t.Fatalf("no notes expected: %+v", row)
			}
		}
	}
	// Append only: not even the table owner changes or deletes a line, a batch or a note.
	for _, q := range []string{`delete from payment_reconciliation_notes`, `update payment_settlement_lines set gross = gross + 1`,
		`delete from payment_settlement_batches`, `update payment_intent_attempts set outcome = 'failed'`} {
		if _, err := r.d.Owner.Exec(ctx, q); err == nil {
			t.Fatalf("%s must be refused", q)
		}
	}

	// Export: the same rows as the screen, money as numbers, formulas neutralised.
	f, err := r.svc.Export(ctx, r.a.biz, "reconciliation", "csv", paymentsapi.ReconQuery{})
	if err != nil || !strings.HasPrefix(f.ContentType, "text/csv") || !strings.HasSuffix(f.FileName, ".csv") {
		t.Fatalf("csv export: %+v %v", f.FileName, err)
	}
	if lines := strings.Split(strings.TrimSpace(string(f.Data)), "\n"); len(lines) != 6 || !strings.HasPrefix(lines[0], "Penyedia,Rujukan,Status") ||
		!strings.Contains(string(f.Data), "Nominal beda") || !strings.Contains(string(f.Data), ",29000,") {
		t.Fatalf("csv export body:\n%s", f.Data)
	}
	x, err := r.svc.Export(ctx, r.a.biz, "settlement", "", paymentsapi.ReconQuery{})
	if err != nil || len(x.Data) < 4 || string(x.Data[:2]) != "PK" || !strings.HasSuffix(x.FileName, ".xlsx") {
		t.Fatalf("xlsx export: %s %v", x.FileName, err)
	}
	sc, _ := r.svc.Export(ctx, r.a.biz, "settlement", "csv", paymentsapi.ReconQuery{})
	if !strings.Contains(string(sc.Data), "Laporan pencairan") || !strings.Contains(string(sc.Data), "94000") {
		t.Fatalf("settlement csv:\n%s", sc.Data)
	}
	if _, err := r.svc.Export(ctx, r.a.biz, "nope", "csv", paymentsapi.ReconQuery{}); err == nil {
		t.Fatal("unknown report accepted")
	}
	if _, err := r.svc.Export(ctx, r.a.biz, "reconciliation", "pdf", paymentsapi.ReconQuery{}); err == nil {
		t.Fatal("unknown format accepted")
	}

	// Tenant isolation as pos_app: B sees none of A's settlement, notes or batches and cannot reach them.
	if page, err := r.svc.Reconcile(ctx, r.b.biz, paymentsapi.ReconQuery{}); err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("B sees A's rows: %+v %v", page, err)
	}
	if rep, _ := r.svc.Report(ctx, r.b.biz, "", nil, nil); len(rep.Days) != 0 || len(rep.Open) != 0 {
		t.Fatalf("B sees A's report: %+v", rep)
	}
	if b, _ := r.svc.Batches(ctx, r.b.biz, ""); len(b) != 0 {
		t.Fatalf("B sees A's batches: %v", b)
	}
	bBy := paymentsapi.Actor{MembershipID: uuid.NullUUID{UUID: r.b.cashier, Valid: true}}
	if _, err := r.svc.AddNote(ctx, r.b.biz, paymentsapi.NoteInput{ProviderCode: "mock", ProviderRef: "MOCK-EXTRA", Note: "x"}, bBy); !sameCode(err, paymentsapi.ErrReconNotFound) {
		t.Fatalf("B notes A's row: %v", err)
	}
	if _, err := r.svc.AddNote(ctx, r.a.biz, paymentsapi.NoteInput{ProviderCode: "mock", ProviderRef: i3.ProviderRef, Note: "x"}, bBy); err == nil {
		t.Fatal("a member of B wrote a note in A")
	}
	err = tenant.New(r.d.App).Tx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select (select count(*) from payment_settlement_lines) + (select count(*) from payment_reconciliation_notes) + (select count(*) from payment_intent_attempts) + (select count(*) from payment_reconciliation)`).Scan(&n); err != nil || n != 0 {
			return fmt.Errorf("B reads %d rows of A (%v)", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The write fence: a row for A cannot be inserted from B's transaction (the failed statement rolls it back).
	err = tenant.New(r.d.App).Tx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into payment_settlement_lines (id, business_id, batch_id, provider_code, provider_ref, paid_at, settlement_date, gross, fee, net)
			values ($1, $2, $1, 'mock', 'X', now(), current_date, 1, 0, 1)`, uuid.New(), r.a.biz)
		return err
	})
	if err == nil {
		t.Fatal("B wrote a line for A")
	}
}

func (r *routingWorld) create2(t *testing.T, sh tenantShop, amount int64) paymentsapi.Intent {
	t.Helper()
	it, err := r.create(sh, amount)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return it
}

func TestSettlementPullFromMockProviders(t *testing.T) {
	r := newRouting(t)
	ctx := context.Background()
	from, to := time.Now().UTC().AddDate(0, 0, -1), time.Now().UTC().AddDate(0, 0, 1)
	pull := func(sh tenantShop, code string) (paymentsapi.ImportResult, error) {
		by := paymentsapi.Actor{MembershipID: uuid.NullUUID{UUID: sh.cashier, Valid: true}}
		return r.svc.Pull(ctx, sh.biz, paymentsapi.SettlementPull{ProviderCode: code, From: from, To: to}, by)
	}

	// The fee is whatever the provider's own data carries: 700 here, nothing where it sent none.
	fee := int64(700)
	a := r.pay(t, r.a, r.create2(t, r.a, 10000), nil, &fee)
	b := r.pay(t, r.a, r.create2(t, r.a, 20000), nil, nil)
	if f, err := r.svc.Simulate(ctx, r.a.biz, r.create2(t, r.a, 5000).ID, "failed", nil); err != nil || f.Status != "failed" {
		t.Fatalf("failed intent: %+v %v", f, err)
	}
	big := int64(99999)
	if _, err := r.svc.SimulateWithFee(ctx, r.a.biz, r.create2(t, r.a, 7000).ID, "paid", nil, &big); err == nil {
		t.Fatal("a fee above the amount was accepted")
	}

	res, err := pull(r.a, "mock")
	if err != nil || res.Inserted != 2 || res.BatchID == nil {
		t.Fatalf("pull mock: %+v %v", res, err)
	}
	type line struct{ gross, fee, net int64 }
	got := map[string]line{}
	rows, err := r.d.Owner.Query(ctx, `select provider_ref, gross, fee, net from payment_settlement_lines where business_id = $1`, r.a.biz)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var ref string
		var l line
		if err := rows.Scan(&ref, &l.gross, &l.fee, &l.net); err != nil {
			t.Fatal(err)
		}
		got[ref] = l
	}
	rows.Close()
	if got[a.ProviderRef] != (line{10000, 700, 9300}) || got[b.ProviderRef] != (line{20000, 0, 20000}) {
		t.Fatalf("lines: %v", got)
	}
	// Mock settles the next day (Asia/Jakarta): a mock rule, checked against the stored date.
	var days int
	if err := r.d.Owner.QueryRow(ctx, `select ((settlement_date) - (paid_at at time zone 'Asia/Jakarta')::date) from payment_settlement_lines where provider_ref = $1`, a.ProviderRef).Scan(&days); err != nil || days != 1 {
		t.Fatalf("mock settlement delay = %d %v", days, err)
	}
	// Pulling again changes nothing.
	if again, err := pull(r.a, "mock"); err != nil || again.Inserted != 0 || again.Duplicates != 2 || again.BatchID != nil {
		t.Fatalf("pull again: %+v %v", again, err)
	}
	for _, st := range r.statuses(t, r.a, paymentsapi.ReconQuery{}) {
		if st != "matched" {
			t.Fatalf("a pulled settlement of the POS's own payments must match: %v", r.statuses(t, r.a, paymentsapi.ReconQuery{}))
		}
	}

	// The second provider has its own ledger, shape and delay (two days).
	r.route(t, r.a, "mock2", "", "")
	m2 := r.pay(t, r.a, r.create2(t, r.a, 30000), nil, func() *int64 { v := int64(500); return &v }())
	if res, err := pull(r.a, "mock2"); err != nil || res.Inserted != 1 {
		t.Fatalf("pull mock2: %+v %v", res, err)
	}
	if err := r.d.Owner.QueryRow(ctx, `select ((settlement_date) - (paid_at at time zone 'Asia/Jakarta')::date) from payment_settlement_lines where provider_ref = $1`, m2.ProviderRef).Scan(&days); err != nil || days != 2 {
		t.Fatalf("mock2 settlement delay = %d %v", days, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from payment_settlement_lines where provider_ref = $1 and fee = 500 and net = 29500 and provider_code = 'mock2'`, m2.ProviderRef); n != 1 {
		t.Fatal("mock2 line wrong")
	}

	// Business B: the mock's ledger is that of one business, so B pulls nothing of A's.
	if res, err := pull(r.b, "mock"); err != nil || res.Inserted != 0 || res.BatchID != nil {
		t.Fatalf("B pulled A's ledger: %+v %v", res, err)
	}
	// Providers without a settlement API, unknown ones and bad ranges.
	if _, err := pull(r.a, "plain"); !sameCode(err, paymentsapi.ErrPullUnsupported) {
		t.Fatalf("plain: %v", err)
	}
	if _, err := pull(r.a, "ghost"); !sameCode(err, paymentsapi.ErrSettlementInvalid) {
		t.Fatalf("ghost: %v", err)
	}
	by := paymentsapi.Actor{MembershipID: uuid.NullUUID{UUID: r.a.cashier, Valid: true}}
	if _, err := r.svc.Pull(ctx, r.a.biz, paymentsapi.SettlementPull{ProviderCode: "mock", From: to, To: from}, by); !sameCode(err, paymentsapi.ErrSettlementInvalid) {
		t.Fatalf("reversed range: %v", err)
	}
	if bs, err := r.svc.Batches(ctx, r.a.biz, "mock2"); err != nil || len(bs) != 1 || bs[0].Source != "pull" || bs[0].LineCount != 1 || bs[0].FeeTotal != 500 {
		t.Fatalf("batches: %+v %v", bs, err)
	}
}
