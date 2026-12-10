//go:build integration

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pos/api/internal/core/catalog"
	"pos/api/internal/core/customers"
	"pos/api/internal/core/platform"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/storage"
	"pos/api/internal/platform/tenant"
)

func newSeeder(t *testing.T, d *dbtest.DB, out *bytes.Buffer) *Seeder {
	t.Helper()
	sec, err := LoadSecrets(getter(testEnv()))
	if err != nil {
		t.Fatal(err)
	}
	run := tenant.New(d.App)
	s := &Seeder{Runner: run, Catalog: catalog.New(run), Secrets: sec, Argon: auth.TestArgon,
		AccountingSecret: []byte("seed-test-accounting-secret-0123456789"), AccountingKeyID: "k1"}
	if st, err := storage.NewLocal(t.TempDir()); err == nil {
		s.Files = platform.NewFiles(run, st, 0)
		s.Blobs = st
	}
	if out != nil { // a nil *bytes.Buffer inside an io.Writer is not a nil writer
		s.Out = out
	}
	return s
}

// scoped runs fn as the owner with one business set, so RLS lets the owner see that business only.
func scoped(t *testing.T, pool *pgxpool.Pool, biz uuid.UUID, fn func(tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err != nil {
		t.Fatal(err)
	}
	fn(tx)
}

func countOf(t *testing.T, tx pgx.Tx, q string, args ...any) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// snapshot is every count the seed is responsible for, per business.
func snapshot(t *testing.T, d *dbtest.DB) map[string]int {
	t.Helper()
	tables := []string{"outlets", "memberships", "devices", "categories", "products", "customers",
		"payment_methods", "modifier_groups", "modifiers", "product_modifier_groups", "stock_balances",
		"stock_movements", "change_log", "business_settings",
		// the parity demo (parity*.go)
		"business_modules", "files", "orders", "order_lines", "payments", "refunds", "shifts", "receivables", "receipt_reviews",
		"finance_entries", "discount_presets", "commission_ledger", "loyalty_points_ledger", "fnb_qr_tables", "purchase_receipts",
		"supplier_bills", "staff_attendance_events", "staff_attendance_schedules", "bundles_items", "storefront_orders",
		"units_variant_units", "pricetypes_variant_prices", "imei_units", "accounting_sync_connections", "accounting_sync_account_map",
		"purchasing_invoice_scans", "stock_transfers"}
	got := map[string]int{}
	for _, b := range plan() {
		scoped(t, d.Owner, sid(b.key), func(tx pgx.Tx) {
			for _, tbl := range tables {
				got[b.key+"/"+tbl] = countOf(t, tx, "select count(*) from "+pgx.Identifier{tbl}.Sanitize()+" where business_id = $1", sid(b.key))
			}
		})
	}
	return got
}

func TestApplyTwiceChangesNothing(t *testing.T) {
	ctx := context.Background()
	d := dbtest.New(t)
	var out bytes.Buffer
	s := newSeeder(t, d, &out)

	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	first := snapshot(t, d)
	if err := s.Apply(ctx); err != nil {
		t.Fatalf("second run: %v", err)
	}
	second := snapshot(t, d)
	for k, v := range first {
		if second[k] != v {
			t.Errorf("%s: %d rows after the first run, %d after the second", k, v, second[k])
		}
	}

	if n := first["A/products"]; n != len(planA().items) {
		t.Errorf("business A has %d products, want %d", n, len(planA().items))
	}
	if n := first["A/outlets"]; n != 2 {
		t.Errorf("business A has %d outlets (one archived), want 2", n)
	}
	for _, k := range []string{"A/categories", "A/modifier_groups", "A/payment_methods", "B/products", "C/products", "C/categories"} {
		if first[k] == 0 {
			t.Errorf("%s is empty", k)
		}
	}
	if first["A/change_log"] < first["A/products"]+first["A/categories"] {
		t.Errorf("devices would miss catalog rows: change_log has %d", first["A/change_log"])
	}

	var businesses int
	if err := d.Owner.QueryRow(ctx, `select count(*) from users where email like '%@pos-test.invalid'`).Scan(&businesses); err != nil {
		t.Fatal(err)
	}
	if businesses != len(accounts) {
		t.Errorf("%d seed accounts, want %d", businesses, len(accounts))
	}
}

// Customer phones are stored in the customers service's form ("0899..."), so the admin search and
// the phone conflict check find them; an older seed's "+62..." is brought to that form on re-run.
func TestCustomerPhonesUseTheServiceForm(t *testing.T) {
	ctx := context.Background()
	d := dbtest.New(t)
	var out bytes.Buffer
	s := newSeeder(t, d, &out)
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	rina := sid("A", "customer", "rina")
	tx, err := d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", sid("A").String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `update customers set phone = '+6289900000011' where business_id = $1 and id = $2`, sid("A"), rina); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	for _, b := range plan() {
		scoped(t, d.Owner, sid(b.key), func(tx pgx.Tx) {
			rows, err := tx.Query(ctx, `select phone from customers where business_id = $1 and phone is not null`, sid(b.key))
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			for rows.Next() {
				var phone string
				if err := rows.Scan(&phone); err != nil {
					t.Fatal(err)
				}
				if norm, ok := customers.NormalizePhone(phone); !ok || norm != phone {
					t.Errorf("business %s: customer phone %q is not in the service form", b.key, phone)
				}
			}
		})
	}
}

func TestAccountsAndPINsCanBeUsed(t *testing.T) {
	ctx := context.Background()
	d := dbtest.New(t)
	s := newSeeder(t, d, nil)
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}

	var hash string
	var verified bool
	if err := d.Owner.QueryRow(ctx, `select password_hash, email_verified_at is not null from users where id = $1`, sid("user", "rani")).Scan(&hash, &verified); err != nil {
		t.Fatal(err)
	}
	if ok, _, _ := auth.VerifyPassword(hash, testEnv()[EnvAccountPassword]); !ok || !verified {
		t.Errorf("owner cannot sign in: password ok=%v verified=%v", ok, verified)
	}

	scoped(t, d.Owner, sid("A"), func(tx pgx.Tx) {
		rows, err := tx.Query(ctx, `select pin_hash, role from memberships where business_id = $1 and status = 'active' and pin_hash is not null`, sid("A"))
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		seen := map[string]bool{}
		for rows.Next() {
			var h, role string
			if err := rows.Scan(&h, &role); err != nil {
				t.Fatal(err)
			}
			seen[role] = true
			matched := false
			for _, p := range []string{testEnv()[EnvPINOwner], testEnv()[EnvPINManager], testEnv()[EnvPINSupervisor], testEnv()[EnvPINCashier], testEnv()[EnvPINCashier2]} {
				if ok, _, _ := auth.VerifyPassword(h, p); ok {
					matched = true
				}
			}
			if !matched {
				t.Errorf("a %s PIN hash matches none of the configured PINs", role)
			}
		}
		for _, r := range []auth.Role{auth.RoleOwner, auth.RoleManager, auth.RoleSupervisor, auth.RoleCashier} {
			if !seen[string(r)] {
				t.Errorf("no active %s with a PIN", r)
			}
		}
	})
}

func TestOutputNeverShowsASecret(t *testing.T) {
	var out bytes.Buffer
	d := dbtest.New(t)
	if err := newSeeder(t, d, &out).Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, v := range testEnv() {
		if strings.Contains(out.String(), v) {
			t.Fatalf("the seed printed a secret:\n%s", out.String())
		}
	}
}

func TestPairedDeviceOnlyWithAToken(t *testing.T) {
	ctx := context.Background()
	d := dbtest.New(t)
	s := newSeeder(t, d, nil)
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	devices := func() int {
		var n int
		scoped(t, d.Owner, sid("A"), func(tx pgx.Tx) {
			n = countOf(t, tx, `select count(*) from devices where business_id = $1 and code <> 'K9'`, sid("A"))
		}) // K9 is the revoked device of the order history
		return n
	}
	if n := devices(); n != 0 {
		t.Fatalf("%d devices without SEED_DEVICE_TOKEN", n)
	}

	tok, hash := auth.NewDeviceToken()
	s.Secrets.DeviceToken = tok
	for i := 0; i < 2; i++ {
		if err := s.Apply(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := devices(); n != 1 {
		t.Fatalf("%d devices, want exactly one", n)
	}
	var got string
	scoped(t, d.Owner, sid("A"), func(tx pgx.Tx) {
		if err := tx.QueryRow(ctx, `select token_hash from devices where business_id = $1 and code = 'K1'`, sid("A")).Scan(&got); err != nil {
			t.Fatal(err)
		}
	})
	if got != hash {
		t.Error("the stored token hash is not the hash of SEED_DEVICE_TOKEN")
	}
}

// Wipe must remove every row of the seed businesses, even in tables that refuse deletes, and leave
// other businesses and the guards untouched.
func TestWipeRemovesSeedBusinessesOnly(t *testing.T) {
	ctx := context.Background()
	d := dbtest.New(t)
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	gen := dbtest.NewGenerator(cat, nil)
	other := uuid.New()
	// Business "C" gets a row in every table (audit log, orders, payments, ...); "other" is a bystander.
	for _, biz := range []uuid.UUID{sid("C"), other} {
		if err := gen.Seed(ctx, d.Owner, biz); err != nil {
			t.Fatalf("generate rows: %v", err)
		}
	}
	// The real seed on top, for A and B and the accounts.
	s := newSeeder(t, d, nil)
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}

	conn, err := pgx.Connect(ctx, d.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var out bytes.Buffer
	if err := Wipe(ctx, conn, &out); err != nil {
		t.Fatalf("wipe: %v\n%s", err, out.String())
	}

	for _, b := range plan() {
		scoped(t, d.Owner, sid(b.key), func(tx pgx.Tx) {
			for table := range cat.Tables {
				col := "business_id"
				if table == "businesses" {
					col = "id"
				} else if !cat.Tables[table].HasColumn("business_id") {
					continue
				}
				if n := countOf(t, tx, "select count(*) from "+pgx.Identifier{table}.Sanitize()+" where "+col+" = $1", sid(b.key)); n != 0 {
					t.Errorf("%s still has %d rows in %s", b.name, n, table)
				}
			}
		})
	}
	scoped(t, d.Owner, other, func(tx pgx.Tx) {
		if n := countOf(t, tx, `select count(*) from businesses where id = $1`, other); n != 1 {
			t.Errorf("the bystander business is gone")
		}
		if n := countOf(t, tx, `select count(*) from audit_log where business_id = $1`, other); n == 0 {
			t.Errorf("the bystander lost its audit log")
		}
	})

	var users int
	if err := d.Owner.QueryRow(ctx, `select count(*) from users where email like '%@pos-test.invalid'`).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if users != 0 {
		t.Errorf("%d seed accounts left", users)
	}

	// Every guard is back on ('O' = enabled), so a normal delete is refused again.
	var off int
	if err := d.Owner.QueryRow(ctx, `
		select count(*) from pg_trigger t join pg_proc p on p.oid = t.tgfoid
		where not t.tgisinternal and p.proname = 'forbid_change' and t.tgenabled <> 'O'`).Scan(&off); err != nil {
		t.Fatal(err)
	}
	if off != 0 {
		t.Errorf("%d append-only guards left switched off", off)
	}
	scoped(t, d.Owner, other, func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `delete from audit_log where business_id = $1`, other); err == nil {
			t.Errorf("audit_log accepts deletes after the wipe")
		}
	})
}

func TestResetBringsTheSeedBack(t *testing.T) {
	ctx := context.Background()
	d := dbtest.New(t)
	s := newSeeder(t, d, nil)
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, d)

	// QA edits and breaks things...
	scoped(t, d.Owner, sid("A"), func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `update products set name = 'RUSAK' where business_id = $1`, sid("A")); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	})
	conn, err := pgx.Connect(ctx, d.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if err := Wipe(ctx, conn, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx); err != nil {
		t.Fatalf("apply after wipe: %v", err)
	}
	after := snapshot(t, d)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s: %d before, %d after reset", k, v, after[k])
		}
	}
	scoped(t, d.Owner, sid("A"), func(tx pgx.Tx) {
		if n := countOf(t, tx, `select count(*) from products where business_id = $1 and name = 'RUSAK'`, sid("A")); n != 0 {
			t.Errorf("%d products still carry the QA edit", n)
		}
	})
}

// The parity demo has what the specs' "Data demo" sections ask for, and its totals are consistent.
func TestParityDemoHasTheSpecNumbers(t *testing.T) {
	ctx := context.Background()
	d := dbtest.New(t)
	s := newSeeder(t, d, nil)
	if err := s.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	a, dd := sid("A"), sid("D")
	want := func(tx pgx.Tx, biz uuid.UUID, label string, n int, q string) {
		t.Helper()
		if got := countOf(t, tx, q, biz); got != n {
			t.Errorf("%s: %d, want %d", label, got, n)
		}
	}
	scoped(t, d.Owner, a, func(tx pgx.Tx) {
		want(tx, a, "customers", 60, `select count(*) from customers where business_id = $1`)
		want(tx, a, "archived customers", 1, `select count(*) from customers where business_id = $1 and archived_at is not null`)
		want(tx, a, "debtors with an open debt", 10, `select count(distinct customer_id) from receivables where business_id = $1 and status = 'open'`)
		want(tx, a, "overdue debts", 2, `select count(*) from receivables where business_id = $1 and status = 'open' and due_date < current_date`)
		want(tx, a, "customers with a limit", 6, `select count(*) from customers where business_id = $1 and receivable_limit is not null`)
		want(tx, a, "reviews", 25, `select count(*) from receipt_reviews where business_id = $1`)
		want(tx, a, "five star reviews", 10, `select count(*) from receipt_reviews where business_id = $1 and rating = 5`)
		want(tx, a, "hidden reviews", 2, `select count(*) from receipt_reviews where business_id = $1 and hidden_at is not null`)
		want(tx, a, "finance entries", 13, `select count(*) from finance_entries where business_id = $1`)
		want(tx, a, "reversals", 1, `select count(*) from finance_entries where business_id = $1 and voids_entry_id is not null`)
		want(tx, a, "bundles", 3, `select count(*) from bundles_products where business_id = $1`)
		want(tx, a, "tables with QR", 6, `select count(*) from fnb_qr_tables where business_id = $1`)
		want(tx, a, "expired QR", 1, `select count(*) from fnb_qr_tables where business_id = $1 and rotated_at < now() - interval '3 hours'`)
		want(tx, a, "suppliers", 5, `select count(*) from purchase_suppliers where business_id = $1`)
		want(tx, a, "sent returns", 2, `select count(*) from purchase_returns where business_id = $1 and status = 'sent'`)
		want(tx, a, "storefront orders", 9, `select count(*) from storefront_orders where business_id = $1`)
		want(tx, a, "commission members", 3, `select count(*) from commission_members where business_id = $1`)
		want(tx, a, "reward rows", 2, `select count(*) from loyalty_rewards where business_id = $1`)
		want(tx, a, "mock accounting connection", 1, `select count(*) from accounting_sync_connections where business_id = $1 and provider = 'mock'`)
		want(tx, a, "invoice scans read by the mock reader", 2, `select count(*) from purchasing_invoice_scans where business_id = $1 and provider = 'mock' and status = 'ready'`)
		want(tx, a, "modules on", len(planA().modules), `select count(*) from business_modules where business_id = $1 and status = 'active'`)
		want(tx, a, "pictures (logo and 6 products)", 7, `select count(*) from files where business_id = $1`)
		want(tx, a, "reversals of refunded orders exceed paid", 0, `select count(*) from orders where business_id = $1 and refunded_total > paid_total`)
		// every paid order is covered by its payments, and every shift matches its payments
		want(tx, a, "paid orders whose payments differ from the total", 0, `
			select count(*) from orders o where o.business_id = $1 and o.status in ('paid', 'partially_refunded', 'refunded')
			and o.paid_total <> (select coalesce(sum(amount), 0) from payments p where p.business_id = o.business_id and p.order_id = o.id)`)
		if n := countOf(t, tx, `select count(*) from orders where business_id = $1`, a); n < 300 {
			t.Errorf("history has %d orders, want a 60 day history", n)
		}
	})
	scoped(t, d.Owner, dd, func(tx pgx.Tx) {
		want(tx, dd, "units", 5, `select count(*) from units_variants where business_id = $1`)
		want(tx, dd, "price types", 3, `select count(*) from pricetypes_types where business_id = $1`)
		want(tx, dd, "typed customers", 5, `select count(*) from pricetypes_customer_types where business_id = $1`)
		want(tx, dd, "IMEI units", 12, `select count(*) from imei_units where business_id = $1`)
		want(tx, dd, "sold IMEI", 1, `select count(*) from imei_units where business_id = $1 and status = 'sold'`)
		want(tx, dd, "outlets", 2, `select count(*) from outlets where business_id = $1 and archived_at is null`)
		want(tx, dd, "completed stock transfers", 1, `select count(*) from stock_transfers where business_id = $1 and status = 'received'`)
		want(tx, dd, "transfer stock movements", 6, `select count(*) from stock_movements where business_id = $1 and reason in ('transfer_out', 'transfer_in')`)
		want(tx, dd, "tax report base known on every multi-tax order", 0, `select count(*) from orders where business_id = $1 and charges ? 'taxes' and exists (
			select 1 from jsonb_array_elements(charges -> 'taxes') t(v) where not (t.v ? 'base'))`)
		if n := countOf(t, tx, `select count(*) from orders where business_id = $1 and charges ? 'taxes' and (charges -> 'taxes' -> 0 ->> 'base')::bigint > 0`, dd); n < 50 {
			t.Errorf("only %d orders carry a tax base", n)
		}
		want(tx, dd, "two taxes", 1, `select count(*) from business_settings where business_id = $1 and jsonb_array_length(extra_taxes) = 1 and tax_name like '%contoh%'`)
		if n := countOf(t, tx, `select count(*) from orders where business_id = $1`, dd); n < 100 {
			t.Errorf("history has %d orders", n)
		}
	})
	// The simple shop stays plain: no modules, no history.
	scoped(t, d.Owner, sid("B"), func(tx pgx.Tx) {
		want(tx, sid("B"), "modules in the simple shop", 0, `select count(*) from business_modules where business_id = $1`)
		want(tx, sid("B"), "orders in the simple shop", 0, `select count(*) from orders where business_id = $1`)
	})
}

func TestLuhnComplete(t *testing.T) {
	for _, imei := range []string{"490154203237518", "356938035643809", "353879234252633"} {
		if got := luhnComplete(imei[:14]); got != imei {
			t.Errorf("luhnComplete(%s) = %s", imei[:14], got)
		}
	}
}
