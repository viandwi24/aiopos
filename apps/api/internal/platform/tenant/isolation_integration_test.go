//go:build integration

package tenant_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/dbtest"
)

// exempt lists the public tables that have no row level security, and why. The structural test
// fails when a table is neither protected nor listed here, so a new table cannot slip through.
var exempt = map[string]string{
	"users":                 "global identity, read by the auth module only (multitenancy.md section 3)",
	"device_pairing_codes":  "looked up by code hash before the business is known; only the auth module reads it (GlobalTx, keyed hash); see multitenancy.md section 3",
	"payment_webhook_inbox": "provider notifications arrive before the business is known (section 3)",
	"idempotency_keys":      "scoped by a hash of the caller identity, touched by httpx only",
	"sessions":              "admin web sessions, found by token hash before any business is known; internal/platform/auth only",
	"otp_challenges":        "one-time codes of an account, not of a business; internal/platform/auth only",
	"auth_attempts":         "rate limit counters keyed by a hash of the account or address; internal/platform/auth only",
	"billing_plans":         "global plan catalogue (limits and price), the same for every business; pos_app may only read it (0033_billing.sql)",
	"billing_module_prices": "global module price list, the same for every business; pos_app may only read it (0033_billing.sql)",
	"billing_bundles":       "global subscription bundle list (months, discount), the same for every business; pos_app may only read it (0063_small_batch.sql)",
}

// lookupPolicies are the only policies besides tenant_isolation, all SELECT only. 0004_auth.sql
// lets auth find a user's memberships or a device by its token before it knows the business, and
// 0006_events_modules.sql lets the outbox dispatcher learn which businesses have unpublished events
// (multitenancy.md section 3). Each table lists the policy it may carry; anything else fails the
// structural test, so a new "just let me read it" policy cannot slip in unnoticed.
var lookupPolicies = map[string]string{
	"devices":     "device_token_lookup",
	"memberships": "member_self_lookup",
	"businesses":  "business_member_lookup",
	// Rows not yet published only; set by tenant.ScanTx, used by the outbox dispatcher.
	"outbox_events": "outbox_scan",
	// One digital receipt link by the hash of its token (0022_receipt_links.sql, CORE-22).
	"receipt_links": "receipt_token_lookup",
	// One payment intent by its provider charge, for a verified webhook (0026_qris_intents_orphans.sql, CORE-17).
	"payment_intents": "payment_intent_provider_lookup",
	// CORE-38: the own-keys webhook finds its account by id before any business is known (0071).
	"payment_provider_accounts": "payment_account_webhook_lookup",
	// One table's QR token, for the public order page (0031_fnb_qr_order.sql, MOD-04).
	"fnb_qr_tables": "qr_token_lookup",
	// The online shop by slug, an order by tracking token hash and a shipment by courier reference (0055 and 0056, PAR-18).
	"storefront_settings":  "storefront_slug_lookup",
	"storefront_orders":    "storefront_order_token_lookup",
	"storefront_shipments": "storefront_shipment_lookup",
}

// ownerPolicies are SELECT-only policies that apply only TO the table owner, never to pos_app or
// PUBLIC. business_scan (0025_business_scan.sql) lets the SECURITY DEFINER function
// scan_business_ids(), owned by the same owner, return business ids to background jobs; pos_app can
// only call that function.
var ownerPolicies = map[string]string{
	"business_scan": "businesses",
	// Lets billing_invoice_business() find the business of an invoice by its provider reference for a signed
	// webhook (0033_billing.sql); pos_app can only call that function.
	"billing_invoice_scan": "billing_invoices",
	// Let online_channel_lookup() (0032_online_orders.sql, MOD-06) and broadcast_recipient_lookup()
	// (0038_broadcast.sql, MOD-10) find the business of a signed webhook by the provider's reference.
	"online_channel_lookup":      "online_channels",
	"broadcast_recipient_lookup": "broadcast_recipients",
	// Lets marketplace_shop_lookup() (0039_marketplace.sql, MOD-11) find the business of a signed webhook by
	// the provider's shop reference; pos_app can only call that function.
	"marketplace_shop_lookup": "marketplace_shops",
	// Let api_key_lookup() and scan_webhook_due_businesses() (0042_public_api.sql, docs/specs/public-api.md) find the
	// business of an API key by its hash and the businesses with a webhook due; pos_app can only call those functions.
	"api_key_lookup":   "api_keys",
	"webhook_due_scan": "webhook_deliveries",
	// CORE-38 (0072). Each is FOR SELECT TO the owner and true only while its own SECURITY DEFINER function runs
	// (it sets app.<scan> for that call), so pos_app can only call the functions: scan_provider_refund_due_businesses(),
	// scan_piti_accounts_due(), piti_merchant_business(), count_piti_registrations(), scan_pending_intent_businesses().
	"provider_refund_due_scan": "payment_provider_refunds",
	"piti_account_scan":        "payment_provider_accounts",
	"pending_intent_scan":      "payment_intents",
}

// TestEveryTableIsProtectedOrExempt: every table has FORCE RLS with the tenant policy, or is listed
// in exempt on purpose, and exempt entries still exist.
func TestEveryTableIsProtectedOrExempt(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()

	policies := map[string][2]string{} // table -> using, with check
	rows, err := w.db.Owner.Query(ctx, `select tablename, policyname, cmd, coalesce(qual, ''), coalesce(with_check, ''), roles::text[] from pg_policies where schemaname = 'public'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var table, name, cmd, qual, check string
		var roles []string
		if err := rows.Scan(&table, &name, &cmd, &qual, &check, &roles); err != nil {
			t.Fatal(err)
		}
		switch {
		case name == "tenant_isolation":
			policies[table] = [2]string{qual, check}
		case lookupPolicies[table] == name:
			if cmd != "SELECT" || check != "" {
				t.Errorf("%s.%s must be read only (FOR SELECT, no WITH CHECK): %s %q", table, name, cmd, check)
			}
		case ownerPolicies[name] == table:
			var owner string
			if err := w.db.Owner.QueryRow(ctx, `select tableowner from pg_tables where schemaname = 'public' and tablename = $1`, table).Scan(&owner); err != nil {
				t.Fatal(err)
			}
			if cmd != "SELECT" || check != "" || len(roles) != 1 || roles[0] != owner {
				t.Errorf("%s.%s must be FOR SELECT TO %s (the owner) only, no WITH CHECK: %s %v %q", table, name, owner, cmd, roles, check)
			}
		default:
			t.Errorf("%s: unexpected policy %q", table, name)
		}
	}
	rows.Close()

	for name, tbl := range w.cat.Tables {
		_, isExempt := exempt[name]
		switch {
		case tbl.RLS && isExempt:
			t.Errorf("%s has RLS but is listed as exempt; remove it from exempt", name)
		case tbl.RLS:
			if !tbl.Forced {
				t.Errorf("%s: RLS is enabled but not FORCE: the table owner would see every business", name)
			}
			p, ok := policies[name]
			if !ok {
				t.Errorf("%s: RLS on, but no tenant_isolation policy (nobody sees any row)", name)
				continue
			}
			for i, kind := range []string{"USING", "WITH CHECK"} {
				if !strings.Contains(p[i], "app_business_id()") {
					t.Errorf("%s: policy %s does not use app_business_id(): %q", name, kind, p[i])
				}
			}
			if !tbl.HasColumn(scopeColumn(name)) {
				t.Errorf("%s: no %s column to scope by", name, scopeColumn(name))
			}
		case !isExempt:
			t.Errorf("table %s has no row level security and is not in exempt. Add RLS in a migration (see 0002_rls.sql) or, if it is global by design, list it in exempt with a reason", name)
		}
	}
	for name := range exempt {
		if w.cat.Tables[name] == nil {
			t.Errorf("exempt lists %s, which does not exist; remove it", name)
		}
	}
}

// TestTenantTablesUseCompositeForeignKeys: a foreign key between two tenant tables must carry
// business_id on both sides, so a row can never point at another business's row.
func TestTenantTablesUseCompositeForeignKeys(t *testing.T) {
	w := newWorld(t)
	for _, fk := range w.cat.FKs {
		from, to := w.cat.Tables[fk.Table], w.cat.Tables[fk.RefTable]
		if !from.RLS || !to.RLS || fk.RefTable == "businesses" {
			continue
		}
		hasLocal, hasRemote := false, false
		for i := range fk.Cols {
			if fk.Cols[i] == "business_id" && fk.RefCols[i] == "business_id" {
				hasLocal, hasRemote = true, true
			}
		}
		if !hasLocal || !hasRemote {
			t.Errorf("%s(%s) -> %s(%s) is not composite on business_id", fk.Table, strings.Join(fk.Cols, ","), fk.RefTable, strings.Join(fk.RefCols, ","))
		}
	}
}

// TestIsolationEveryTable: for every protected table, the application role in business A can read
// only A, cannot touch B's rows, cannot write into B, and sees nothing without a business.
func TestIsolationEveryTable(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if len(w.cat.Tenant) < 30 {
		t.Fatalf("only %d protected tables found; the catalog read is wrong", len(w.cat.Tenant))
	}

	for _, table := range w.cat.Tenant {
		table := table
		scope := pgx.Identifier{scopeColumn(table)}.Sanitize()
		qt := pgx.Identifier{table}.Sanitize()

		t.Run(table, func(t *testing.T) {
			wantA, wantB := w.ownerCount(t, table, w.A), w.ownerCount(t, table, w.B)
			if wantA == 0 || wantB == 0 {
				t.Fatalf("fixtures: A has %d rows, B has %d; the generator must put a row in every table", wantA, wantB)
			}

			// 1. Business A reads exactly its own rows.
			err := w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
				n, err := count(ctx, tx, table)
				if err != nil {
					return err
				}
				if n != wantA {
					t.Errorf("A sees %d rows, owns %d", n, wantA)
				}
				var foreign int
				if err := tx.QueryRow(ctx, "select count(*) from "+qt+" where "+scope+" <> $1", w.A).Scan(&foreign); err != nil {
					return err
				}
				if foreign != 0 {
					t.Errorf("A sees %d rows of other businesses", foreign)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			// 2. A names B's rows explicitly: nothing to read, update or delete.
			err = w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
				var n int
				if err := tx.QueryRow(ctx, "select count(*) from "+qt+" where "+scope+" = $1", w.B).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("A reads %d rows of B by naming them", n)
				}
				tag, err := tx.Exec(ctx, "update "+qt+" set "+scope+" = "+scope+" where "+scope+" = $1", w.B)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 0 {
					t.Errorf("A updated %d rows of B", tag.RowsAffected())
				}
				tag, err = tx.Exec(ctx, "delete from "+qt+" where "+scope+" = $1", w.B)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 0 {
					t.Errorf("A deleted %d rows of B", tag.RowsAffected())
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			// 3. A cannot write a row for B, and cannot hand its own row to B.
			err = w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
				cols, vals, err := w.gen.Values(ctx, tx, table, w.B)
				if err != nil {
					return err
				}
				_, err = tx.Exec(ctx, dbtest.InsertSQL(table, cols), vals...)
				return err
			})
			if pgCode(err) != "42501" {
				t.Errorf("insert of a B row as A: %v (want 42501 row-level security violation)", err)
			}
			err = w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, "update "+qt+" set "+scope+" = $1 where "+scope+" = $2", w.B, w.A)
				return err
			})
			if code := pgCode(err); code != "42501" && code != "P0001" { // P0001: append-only trigger fires first
				t.Errorf("moving an A row to B: %v (want 42501 or an append-only refusal)", err)
			}
			if got := w.ownerCount(t, table, w.B); got != wantB {
				t.Errorf("B has %d rows after A's attempts, had %d", got, wantB)
			}

			// 4. No business set: nothing visible, nothing writable.
			err = w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				n, err := count(ctx, tx, table)
				if err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("without a business %d rows are visible", n)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			err = w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				cols, vals, err := w.gen.Values(ctx, tx, table, w.A)
				if err != nil {
					return err
				}
				_, err = tx.Exec(ctx, dbtest.InsertSQL(table, cols), vals...)
				return err
			})
			if pgCode(err) != "42501" {
				t.Errorf("insert without a business: %v (want 42501)", err)
			}
		})
	}
}

// TestBusinessScanGivesIdsOnly: pos_app cannot read other businesses, even with the setting on; the only
// way across businesses is scan_business_ids(), which returns ids of businesses not deleted.
func TestBusinessScanGivesIdsOnly(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	tx, err := w.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var visible int
	if err := tx.QueryRow(ctx, `select count(*) from businesses`).Scan(&visible); err != nil || visible != 0 {
		t.Fatalf("pos_app without a business sees %d businesses (%v)", visible, err)
	}
	if _, err := tx.Exec(ctx, `select set_config('app.scan_businesses', 'on', true)`); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `select count(*) from businesses`).Scan(&visible); err != nil || visible != 0 {
		t.Fatalf("a session setting opened businesses to pos_app: %d (%v)", visible, err)
	}
	var ids []uuid.UUID
	rows, err := tx.Query(ctx, `select scan_business_ids()`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	if !seen[w.A] || !seen[w.B] {
		t.Fatalf("scan_business_ids() = %v, want both test businesses", ids)
	}
	// pos_app switching the setting on or off changes nothing: the policy is not for pos_app.
	var after string
	if err := tx.QueryRow(ctx, `select set_config('app.scan_businesses', 'off', true)`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `select count(*) from businesses`).Scan(&visible); err != nil || visible != 0 {
		t.Fatalf("pos_app sees %d businesses after the scan (%v)", visible, err)
	}
}
