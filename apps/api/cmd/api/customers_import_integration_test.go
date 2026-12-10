//go:build integration

package main

// Customer import, export and report (PAR-04) over real Postgres, as the pos_app role.

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"pos/api/internal/core/customers"
	customersapi "pos/api/internal/core/customers/api"
	"pos/api/internal/core/platform"
	"pos/api/internal/core/reports"
	reportsapi "pos/api/internal/core/reports/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

func importOwner(k *kasbonWorld) customersapi.Actor {
	return customersapi.Actor{MembershipID: k.owner, Perms: auth.Effective(auth.RoleOwner, nil, nil), Scope: auth.ScopeAll()}
}

func importErrs(res customersapi.ImportResult) map[string]string {
	out := map[string]string{}
	for _, e := range res.Errors {
		out[fmt.Sprintf("%d/%s", e.Row, e.Column)] = e.Code
	}
	return out
}

func TestCustomerImport(t *testing.T) {
	k := newKasbonWorld(t)
	ctx := context.Background()
	svc := customers.New(tenant.New(k.d.App))
	owner := importOwner(k)
	biz := k.a.biz
	run := func(csv string, mod ...func(*customersapi.ImportRequest)) customersapi.ImportResult {
		t.Helper()
		in := customersapi.ImportRequest{FileName: "pelanggan.csv", Data: []byte(csv)}
		for _, m := range mod {
			m(&in)
		}
		res, err := svc.ImportCustomers(ctx, biz, in, owner)
		if err != nil {
			t.Fatalf("import: %v", err)
		}
		return res
	}
	rows := func() int { return k.count(t, biz, `select count(*) from customers`) }
	before := rows() // Pak Anton

	good := "nama,nomor hp,catatan,batas kasbon\n" +
		"Bu Sri,0813-1111-2222,Langganan pagi,\"Rp 250.000\"\n" +
		"Pak Budi,+62 812 3333 4444,,\n" +
		"Mbak Ani,6281255556666,,100000\n" +
		"Pak Tanpa Nomor,,tetangga,\n"

	t.Run("dry run writes nothing", func(t *testing.T) {
		res := run(good, func(in *customersapi.ImportRequest) { in.DryRun = true })
		if res.Committed || res.Created != 4 || len(res.Errors) != 0 || rows() != before {
			t.Fatalf("dry run %+v, rows %d", res, rows())
		}
	})

	t.Run("the first import creates, the second changes nothing", func(t *testing.T) {
		res := run(good)
		if !res.Committed || res.Created != 4 || res.ImportID == nil {
			t.Fatalf("import %+v", res)
		}
		if rows() != before+4 {
			t.Fatalf("customers %d", rows())
		}
		// Phones are normalised the way customer.upsert does it.
		for _, p := range []string{"081311112222", "081233334444", "081255556666"} {
			if n := k.count(t, biz, `select count(*) from customers where phone = $1`, p); n != 1 {
				t.Fatalf("phone %s held by %d customers", p, n)
			}
		}
		if n := k.count(t, biz, `select count(*) from customers where name = 'Bu Sri' and receivable_limit = 250000 and note = 'Langganan pagi'`); n != 1 {
			t.Fatal("limit or note not saved")
		}
		changes := k.count(t, biz, `select count(*) from change_log where entity = 'customer'`)
		again := run(good)
		if again.Created != 0 || again.Skipped != 4 || again.Committed || rows() != before+4 {
			t.Fatalf("second import %+v rows %d", again, rows())
		}
		upd := run(good, func(in *customersapi.ImportRequest) { in.OnExisting = customersapi.ImportExistingUpdate })
		if upd.Created != 0 || upd.Updated != 0 || upd.Skipped != 4 || rows() != before+4 {
			t.Fatalf("update import of identical data %+v", upd)
		}
		if n := k.count(t, biz, `select count(*) from change_log where entity = 'customer'`); n != changes {
			t.Fatalf("change_log grew %d -> %d without a change", changes, n)
		}
		if n := k.count(t, biz, `select count(*) from customer_imports`); n != 1 {
			t.Fatalf("%d import log rows, want 1 (only the committed one)", n)
		}
		if n := k.count(t, biz, `select count(*) from audit_log where action = 'customers.imported'`); n != 1 {
			t.Fatalf("%d audit rows", n)
		}
	})

	t.Run("on_existing update applies the filled cells only", func(t *testing.T) {
		file := "nama,nomor hp,catatan,batas kasbon\nBu Sri Wahyuni,081311112222,,300000\n"
		res := run(file, func(in *customersapi.ImportRequest) { in.OnExisting = customersapi.ImportExistingUpdate })
		if res.Updated != 1 || !res.Committed {
			t.Fatalf("update %+v", res)
		}
		if n := k.count(t, biz, `select count(*) from customers where phone = '081311112222' and name = 'Bu Sri Wahyuni' and receivable_limit = 300000 and note = 'Langganan pagi'`); n != 1 {
			t.Fatal("update did not apply, or cleared the note it was not given")
		}
		// A row without a phone finds the earlier customer without one, by name.
		res = run("nama,nomor hp\npak tanpa nomor,\n")
		if res.Skipped != 1 || res.Created != 0 {
			t.Fatalf("by name %+v", res)
		}
	})

	t.Run("a bad file reports row and column, and all_or_nothing writes nothing", func(t *testing.T) {
		bad := "nama,nomor hp,batas kasbon\n" +
			"Baru Satu,0899-0000-0001,\n" + // row 2: fine
			"Baru Dua,abc,\n" + // row 3: not a phone
			",0899-0000-0003,\n" + // row 4: no name
			"Baru Empat,+62 899 0000 0001,\n" + // row 5: the phone of row 2
			"Baru Lima,0899-0000-0005,\"1,5\"\n" + // row 6: not rupiah
			"Dobel,,\n" + // row 7
			"dobel,,\n" // row 8: same name, both without phone
		before := rows()
		res := run(bad)
		got := importErrs(res)
		want := map[string]string{
			"3/nomor hp": "invalid_phone", "4/nama": "required", "5/nomor hp": "duplicate_in_file",
			"6/batas kasbon": "not_rupiah", "8/nama": "duplicate_in_file",
		}
		if len(got) != len(want) {
			t.Fatalf("errors %v, want %v", got, want)
		}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("errors %v, want %v", got, want)
			}
		}
		if res.Committed || rows() != before || res.ValidRows != 2 {
			t.Fatalf("all_or_nothing wrote: %+v rows %d", res, rows())
		}
		res = run(bad, func(in *customersapi.ImportRequest) { in.Mode = customersapi.ImportModeValidOnly })
		if !res.Committed || res.Created != 2 || rows() != before+2 {
			t.Fatalf("valid_only %+v rows %d", res, rows())
		}
	})

	t.Run("the kasbon of a customer is never touched", func(t *testing.T) {
		due := time.Now().AddDate(0, 0, 7).Format(time.DateOnly)
		s, rid := k.kasbonSale(k.customer, due)
		want(t, k.pushSale(t, k.cashier, s), syncapi.Applied, "")
		amount, paid, status, _, _ := k.receivableRow(t, rid)
		file := "nama,nomor hp,catatan,batas kasbon\nPak Anton,,Sudah lunas semua,0\n"
		res := run(file, func(in *customersapi.ImportRequest) { in.OnExisting = customersapi.ImportExistingUpdate })
		// Pak Anton has no phone: matched by name among customers without one.
		if res.Updated != 1 {
			t.Fatalf("update %+v", res)
		}
		a2, p2, s2, _, _ := k.receivableRow(t, rid)
		if a2 != amount || p2 != paid || s2 != status {
			t.Fatalf("kasbon changed: %d/%d/%s -> %d/%d/%s", amount, paid, status, a2, p2, s2)
		}
		if n := k.count(t, biz, `select count(*) from receivables`); n != 1 {
			t.Fatalf("%d receivables", n)
		}
	})

	t.Run("an archived customer is found by phone and stays archived on update", func(t *testing.T) {
		k.exec(t, biz, `update customers set archived_at = now() where phone = '081233334444'`)
		res := run("nama,nomor hp\nPak Budi,0812 3333 4444\n")
		if res.Skipped != 1 {
			t.Fatalf("skip %+v", res)
		}
		res = run("nama,nomor hp\nPak Budi,0812 3333 4444\n", func(in *customersapi.ImportRequest) { in.OnExisting = customersapi.ImportExistingUpdate })
		if res.Updated != 0 || res.Skipped != 1 || k.count(t, biz, `select count(*) from customers where phone = '081233334444' and archived_at is not null`) != 1 {
			t.Fatalf("an import must not restore %+v", res)
		}
		res = run("nama,nomor hp,catatan\nPak Budi,0812 3333 4444,catatan baru\n", func(in *customersapi.ImportRequest) { in.OnExisting = customersapi.ImportExistingUpdate })
		if res.Updated != 1 || k.count(t, biz, `select count(*) from customers where phone = '081233334444' and archived_at is not null`) != 1 {
			t.Fatalf("update keeps it archived %+v", res)
		}
	})

	t.Run("a limit needs receivable.over_limit", func(t *testing.T) {
		cashier := customersapi.Actor{MembershipID: k.cashier, Perms: auth.Effective(auth.RoleCashier, nil, nil), Scope: auth.ScopeAll()}
		res, err := svc.ImportCustomers(ctx, biz, customersapi.ImportRequest{Data: []byte("nama,batas kasbon\nPak Limit,50000\n")}, cashier)
		if err != nil || importErrs(res)["2/batas kasbon"] != "limit_forbidden" || res.Committed {
			t.Fatalf("cashier limit %+v %v", res, err)
		}
	})

	t.Run("Excel numbers lose the leading zero", func(t *testing.T) {
		res := run("nama,nomor hp\nPak Excel,81299990000\n")
		if !res.Committed || k.count(t, biz, `select count(*) from customers where phone = '081299990000'`) != 1 {
			t.Fatalf("%+v", res)
		}
	})

	t.Run("limits of the file", func(t *testing.T) {
		if _, err := svc.ImportCustomers(ctx, biz, customersapi.ImportRequest{Data: []byte("nomor hp\n0812\n")}, owner); err == nil {
			t.Fatal("a file without the name column was accepted")
		}
		var b strings.Builder
		b.WriteString("nama\n")
		for i := 0; i <= customersapi.MaxImportRows; i++ {
			fmt.Fprintf(&b, "X%d\n", i)
		}
		if _, err := svc.ImportCustomers(ctx, biz, customersapi.ImportRequest{Data: []byte(b.String())}, owner); err == nil {
			t.Fatal("5.001 rows were accepted")
		}
	})

	t.Run("the template is itself an importable file", func(t *testing.T) {
		for _, format := range []string{"xlsx", "csv"} {
			f, err := svc.ImportTemplate(format)
			if err != nil || len(f.Data) == 0 {
				t.Fatalf("template %s: %v", format, err)
			}
			res, err := svc.ImportCustomers(ctx, biz, customersapi.ImportRequest{Data: f.Data, DryRun: true}, owner)
			if err != nil || res.ValidRows != 1 || len(res.Errors) != 0 {
				t.Fatalf("template %s imports as %+v %v", format, res, err)
			}
		}
		if _, err := svc.ImportTemplate("pdf"); err == nil {
			t.Fatal("pdf template")
		}
	})

	t.Run("an xlsx file reads like a csv", func(t *testing.T) {
		f := excelize.NewFile()
		_ = f.SetSheetRow("Sheet1", "A1", &[]any{"Nama", "No. HP", "Catatan"})
		_ = f.SetSheetRow("Sheet1", "A2", &[]any{"Pak Xlsx", "0877 1234 5678", "dari Excel"})
		_ = f.SetSheetRow("Sheet1", "A3", &[]any{"Bu Xlsx", 877123456789, nil}) // a number cell, zero lost
		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			t.Fatal(err)
		}
		res, err := svc.ImportCustomers(ctx, biz, customersapi.ImportRequest{Data: buf.Bytes()}, owner)
		if err != nil || res.Created != 2 || k.count(t, biz, `select count(*) from customers where phone in ('087712345678', '0877123456789')`) != 2 {
			t.Fatalf("xlsx %+v %v", res, err)
		}
	})

	t.Run("another business sees nothing of it, as pos_app", func(t *testing.T) {
		var n int
		tx, err := k.d.App.Begin(ctx) // pos_app: row level security applies
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", k.b.biz.String()); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, `select count(*) from customer_imports`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("business B sees %d import rows (%v)", n, err)
		}
		if err := tx.QueryRow(ctx, `select count(*) from customer_imports where business_id = $1`, k.a.biz).Scan(&n); err != nil || n != 0 {
			t.Fatalf("business B reads the rows of A: %d (%v)", n, err)
		}
		page, err := svc.ListCustomers(ctx, k.b.biz, customersapi.CustomerFilter{})
		if err != nil || len(page.Items) != 0 {
			t.Fatalf("business B sees %d customers (%v)", len(page.Items), err)
		}
		f, err := svc.ExportCustomers(ctx, k.b.biz, "csv", true, owner)
		if err != nil || strings.Contains(string(f.Data), "Bu Sri") {
			t.Fatalf("business B exports Bu Sri: %v", err)
		}
	})

	t.Run("import log rows are never changed", func(t *testing.T) {
		for _, q := range []string{`delete from customer_imports`, `update customer_imports set created_count = 0`} {
			tx, err := k.d.Owner.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			_, err = tx.Exec(ctx, q)
			_ = tx.Rollback(ctx)
			if err == nil {
				t.Errorf("%s: allowed", q)
			}
		}
	})
}

// The demo files in docs/demo are what a tester imports: 30 rows, two of them wrong on purpose.
func TestCustomerImportDemoFiles(t *testing.T) {
	k := newKasbonWorld(t)
	svc := customers.New(tenant.New(k.d.App))
	for _, name := range []string{"pelanggan-impor.csv", "pelanggan-impor.xlsx"} {
		data, err := os.ReadFile("../../../../docs/demo/" + name)
		if err != nil {
			t.Fatal(err)
		}
		res, err := svc.ImportCustomers(context.Background(), k.a.biz, customersapi.ImportRequest{FileName: name, Data: data, DryRun: true}, importOwner(k))
		got := importErrs(res)
		if err != nil || res.TotalRows != 30 || res.ValidRows != 28 || len(got) != 2 || got["28/nomor hp"] != "invalid_phone" || got["29/nomor hp"] != "duplicate_in_file" {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
	}
}

func TestCustomerImportThousandRows(t *testing.T) {
	k := newKasbonWorld(t)
	svc := customers.New(tenant.New(k.d.App))
	var b strings.Builder
	b.WriteString("nama,nomor hp,catatan\n")
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&b, "Pelanggan %04d,0812%08d,catatan %d\n", i, 10000000+i, i)
	}
	start := time.Now()
	res, err := svc.ImportCustomers(context.Background(), k.a.biz, customersapi.ImportRequest{FileName: "seribu.csv", Data: []byte(b.String())}, importOwner(k))
	took := time.Since(start)
	if err != nil || !res.Committed || res.Created != 1000 {
		t.Fatalf("import %+v %v", res, err)
	}
	if took > 30*time.Second {
		t.Fatalf("1.000 rows took %s, want under 30s", took)
	}
	t.Logf("1.000 rows in %s", took)
	again, err := svc.ImportCustomers(context.Background(), k.a.biz, customersapi.ImportRequest{Data: []byte(b.String())}, importOwner(k))
	if err != nil || again.Created != 0 || again.Skipped != 1000 {
		t.Fatalf("second import %+v %v", again, err)
	}
	if n := k.count(t, k.a.biz, `select count(*) from customers`); n != 1001 {
		t.Fatalf("%d customers, want 1001", n)
	}
}

func TestCustomerExport(t *testing.T) {
	k := newKasbonWorld(t)
	ctx := context.Background()
	svc := customers.New(tenant.New(k.d.App))
	owner := importOwner(k)
	k.exec(t, k.a.biz, `insert into customers (id, business_id, name, phone, note, receivable_limit, created_at, phone_conflict)
		values ($1, $2, '=Bu Rumus', '081200001111', 'catatan', 50000, now(), '081299998888')`, uuid.New(), k.a.biz)
	k.exec(t, k.a.biz, `insert into customers (id, business_id, name, created_at, archived_at) values ($1, $2, 'Lama', now(), now())`, uuid.New(), k.a.biz)

	f, err := svc.ExportCustomers(ctx, k.a.biz, "csv", false, owner)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(f.Data), "\xef\xbb\xbf"))).ReadAll()
	if err != nil || len(recs) != 3 { // header, Pak Anton, Bu Rumus (Lama is archived)
		t.Fatalf("csv %v %v", recs, err)
	}
	if strings.Join(recs[0], ",") != "nama,nomor hp,catatan,batas kasbon,sisa kasbon,status" {
		t.Fatalf("header %v", recs[0])
	}
	if strings.Contains(string(f.Data), "081299998888") {
		t.Fatal("the export leaks phone_conflict")
	}
	if recs[1][0] != "'=Bu Rumus" {
		t.Fatalf("formula not defused: %q", recs[1][0])
	}
	if !strings.HasPrefix(f.FileName, "pelanggan-") || !strings.HasSuffix(f.FileName, ".csv") {
		t.Fatalf("file name %q", f.FileName)
	}
	all, err := svc.ExportCustomers(ctx, k.a.biz, "xlsx", true, owner)
	if err != nil {
		t.Fatal(err)
	}
	x, err := excelize.OpenReader(bytes.NewReader(all.Data))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := x.GetRows("Pelanggan")
	if len(got) != 4 {
		t.Fatalf("xlsx rows %v", got)
	}
	if n := k.count(t, k.a.biz, `select count(*) from audit_log where action = 'customers.exported'`); n != 2 {
		t.Fatalf("%d export audit rows", n)
	}
	// Round trip: what was exported imports back as all-skipped.
	res, err := svc.ImportCustomers(ctx, k.a.biz, customersapi.ImportRequest{Data: all.Data, DryRun: true}, owner)
	if err != nil || len(res.Errors) != 0 || res.Created != 0 {
		t.Fatalf("round trip %+v %v", res, err)
	}
}

func TestCustomerReport(t *testing.T) {
	k := newKasbonWorld(t)
	ctx := context.Background()
	svc := reports.New(tenant.New(k.d.App), platform.Business{})
	tini := uuid.New()
	k.exec(t, k.a.biz, `insert into customers (id, business_id, name, phone, created_at) values ($1, $2, 'Bu Tini', '081200002222', now())`, tini, k.a.biz)

	sellTo := func(customer uuid.UUID, at time.Time) *sale {
		s := k.a.sale()
		ts := at.UTC().Format(time.RFC3339Nano)
		s.order["shift_id"], s.order["created_at"], s.order["closed_at"], s.order["customer_id"] = k.shift, ts, ts, customer
		for _, l := range s.lines {
			l["created_at"] = ts
		}
		id := s.id()
		s.payments = []map[string]any{
			{"id": uuid.New(), "order_id": id, "method_code": "cash", "amount": 20000, "tendered": 20000, "change_due": 0, "created_at": ts},
			{"id": uuid.New(), "order_id": id, "method_code": "card", "amount": 35500, "reference": "EDC 1", "created_at": ts},
		}
		want(t, k.push(t, k.a, k.cashier, s), syncapi.Applied, "")
		return s
	}
	first := sellTo(k.customer, time.Now().Add(-30*time.Minute))
	sellTo(k.customer, time.Now().Add(-20*time.Minute))
	sellTo(tini, time.Now().Add(-10*time.Minute))
	// A sale without a customer never shows up here.
	plain := k.a.sale()
	plain.order["shift_id"] = k.shift
	want(t, k.push(t, k.a, k.cashier, plain), syncapi.Applied, "")
	// Pak Anton owes a kasbon too.
	due := time.Now().AddDate(0, 0, 7).Format(time.DateOnly)
	ks, _ := k.kasbonSale(k.customer, due)
	want(t, k.pushSale(t, k.cashier, ks), syncapi.Applied, "")
	// One coffee of his first sale goes back: 15.000 + 1.650 tax, on today's date.
	coffee := first.lines[0]["id"].(uuid.UUID)
	want(t, k.send(t, "refund.create", k.cashier, k.supervisor,
		refundBody(first.id(), k.shift, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	// An open bill of Bu Tini voided: cancelled orders are not counted.
	bill, _, _ := k.openBill(t, k.shift)
	k.exec(t, k.a.biz, `update orders set customer_id = $1 where id = $2`, tini, bill)
	want(t, k.send(t, "order.void", k.supervisor, uuid.Nil, map[string]any{"order_id": bill, "reason_code": "customer_cancelled"}), syncapi.Applied, "")

	jkt, _ := time.LoadLocation("Asia/Jakarta")
	today := time.Now().In(jkt)
	q := reportsapi.CustomerQuery{SalesQuery: reportsapi.SalesQuery{
		From: today.AddDate(0, 0, -1).Format("2006-01-02"), To: today.Format("2006-01-02"),
	}}
	rep, err := svc.Customers(ctx, k.a.biz, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Customers) != 2 || rep.Sort != "spent" {
		t.Fatalf("report %+v", rep)
	}
	anton := rep.Customers[0]
	if anton.Name != "Pak Anton" {
		t.Fatalf("the biggest spender is not first: %+v", rep.Customers)
	}
	// Figures by hand: two cash+card sales of 55.500 and a kasbon sale of 55.500.
	if anton.OrderCount != 3 || anton.TotalSpent != 166500 || anton.Refunds != 16650 || anton.NetSpent != 149850 ||
		anton.AverageOrder != 55500 || anton.Outstanding != 55500 || anton.LastVisit == nil {
		t.Fatalf("Pak Anton %+v", anton)
	}
	tin := rep.Customers[1]
	if tin.OrderCount != 1 || tin.TotalSpent != 55500 || tin.Refunds != 0 || tin.Outstanding != 0 || tin.Phone == nil || *tin.Phone != "081200002222" {
		t.Fatalf("Bu Tini %+v", tin)
	}
	if rep.Totals.OrderCount != 4 || rep.Totals.TotalSpent != 222000 || rep.Totals.NetSpent != 205350 || rep.Totals.Outstanding != 55500 {
		t.Fatalf("totals %+v", rep.Totals)
	}

	t.Run("the figures are the sum of the customer's orders", func(t *testing.T) {
		for _, c := range rep.Customers {
			var sum, n int64
			page, err := svc.ListOrders(ctx, k.a.biz, reportsapi.OrderQuery{
				Range: reportsapi.Range{From: q.From, To: q.To}, CustomerID: c.CustomerID, Limit: reportsapi.MaxPage,
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range page.Items {
				if o.Status == "voided" || o.Status == "open" {
					continue
				}
				sum += o.Total
				n++
			}
			if sum != c.TotalSpent || n != c.OrderCount {
				t.Fatalf("%s: report %d over %d orders, orders list %d over %d", c.Name, c.TotalSpent, c.OrderCount, sum, n)
			}
		}
	})

	t.Run("sorting", func(t *testing.T) {
		for sortBy, first := range map[string]string{"name": "Bu Tini", "orders": "Pak Anton", "outstanding": "Pak Anton", "last_visit": "Pak Anton", "spent": "Pak Anton"} {
			qq := q
			qq.Sort = sortBy
			r, err := svc.Customers(ctx, k.a.biz, qq)
			if err != nil || r.Customers[0].Name != first {
				t.Fatalf("sort %s: %v %+v", sortBy, err, r.Customers)
			}
		}
		qq := q
		qq.Sort = "nonsense"
		if _, err := svc.Customers(ctx, k.a.biz, qq); err == nil {
			t.Fatal("unknown sort accepted")
		}
	})

	t.Run("a refund counts on the day it was made", func(t *testing.T) {
		qq := q
		qq.From, qq.To = today.AddDate(0, 0, -10).Format("2006-01-02"), today.AddDate(0, 0, -5).Format("2006-01-02")
		r, err := svc.Customers(ctx, k.a.biz, qq)
		if err != nil || len(r.Customers) != 0 {
			t.Fatalf("an earlier range holds %+v %v", r.Customers, err)
		}
	})

	t.Run("outlet scope and other businesses", func(t *testing.T) {
		qq := q
		qq.Outlets = []uuid.UUID{} // no outlet at all
		r, err := svc.Customers(ctx, k.a.biz, qq)
		if err != nil || len(r.Customers) != 0 {
			t.Fatalf("empty scope %+v %v", r.Customers, err)
		}
		r, err = svc.Customers(ctx, k.b.biz, q)
		if err != nil || len(r.Customers) != 0 {
			t.Fatalf("business B %+v %v", r.Customers, err)
		}
	})

	t.Run("export", func(t *testing.T) {
		f, err := svc.ExportCustomers(ctx, k.a.biz, "csv", q)
		if err != nil {
			t.Fatal(err)
		}
		recs, err := csv.NewReader(bytes.NewReader(f.Data)).ReadAll()
		if err != nil || len(recs) != 4 || recs[1][0] != "Pak Anton" || recs[3][0] != "Total" || recs[3][3] != "222000" {
			t.Fatalf("csv %v %v", recs, err)
		}
		if f.FileName != fmt.Sprintf("laporan-customers-%s-%s.csv", q.From, q.To) {
			t.Fatalf("file name %q", f.FileName)
		}
		x, err := svc.ExportCustomers(ctx, k.a.biz, "xlsx", q)
		if err != nil || len(x.Data) == 0 {
			t.Fatalf("xlsx %v", err)
		}
		if _, err := svc.ExportCustomers(ctx, k.a.biz, "pdf", q); err == nil {
			t.Fatal("pdf export")
		}
	})
}
