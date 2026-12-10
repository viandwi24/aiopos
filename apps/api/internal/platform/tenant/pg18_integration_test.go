//go:build integration

package tenant_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/dbtest"
)

// TestPG18Retest repeats, on PostgreSQL 18, the checks docs/architecture/multitenancy.md section 9
// recorded on 16. Each subtest is one sentence of that section. Row isolation itself (no rows
// without a business, no cross-business update, rejected insert, no leak) is in
// isolation_integration_test.go and tenant_integration_test.go.
func TestPG18Retest(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()

	t.Run("server is PostgreSQL 18 or newer", func(t *testing.T) {
		var version string
		var num int
		if err := w.db.Owner.QueryRow(ctx, "select version(), current_setting('server_version_num')::int").Scan(&version, &num); err != nil {
			t.Fatal(err)
		}
		t.Log(version)
		if num < 180000 {
			t.Fatalf("server_version_num = %d: run the integration tests on PostgreSQL 18 (docker compose up -d db)", num)
		}
	})

	t.Run("runtime role is not superuser and cannot bypass RLS", func(t *testing.T) {
		var super, bypass bool
		var user string
		err := w.db.App.QueryRow(ctx, `
			select r.rolsuper, r.rolbypassrls, current_user
			from pg_roles r where r.rolname = current_user`).Scan(&super, &bypass, &user)
		if err != nil {
			t.Fatal(err)
		}
		if user != "pos_app" || super || bypass {
			t.Fatalf("API runs as %q (superuser=%v bypassrls=%v); it must be pos_app without either", user, super, bypass)
		}
		var owns int
		if err := w.db.App.QueryRow(ctx, "select count(*) from pg_tables where schemaname = 'public' and tableowner = current_user").Scan(&owns); err != nil {
			t.Fatal(err)
		}
		if owns != 0 {
			t.Fatalf("pos_app owns %d tables: an owner could change policies", owns)
		}
	})

	t.Run("a second open shift for the same drawer is rejected", func(t *testing.T) {
		err := w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
			cols, vals, err := w.gen.Values(ctx, tx, "shifts", w.A)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, dbtest.InsertSQL("shifts", cols), vals...)
			return err
		})
		if pgCode(err) != "23505" || !strings.Contains(err.Error(), "shifts_one_open_per_drawer") {
			t.Fatalf("err = %v, want unique violation shifts_one_open_per_drawer", err)
		}
	})

	t.Run("append-only tables refuse update and delete", func(t *testing.T) {
		for _, table := range []string{"audit_log", "stock_movements", "cash_movements", "refunds"} {
			qt := pgx.Identifier{table}.Sanitize()
			for _, stmt := range []string{
				"delete from " + qt + " where business_id = $1",
				"update " + qt + " set business_id = business_id where business_id = $1",
			} {
				err := w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
					_, err := tx.Exec(ctx, stmt, w.A)
					return err
				})
				if pgCode(err) != "P0001" || !strings.Contains(err.Error(), "tidak boleh diubah atau dihapus") {
					t.Errorf("%s: err = %v, want the append-only trigger", stmt, err)
				}
			}
		}
	})

	t.Run("orders, lines and payments cannot be deleted but can change status", func(t *testing.T) {
		for _, table := range []string{"orders", "order_lines", "payments"} {
			qt := pgx.Identifier{table}.Sanitize()
			err := w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, "delete from "+qt+" where business_id = $1", w.A)
				return err
			})
			if pgCode(err) != "P0001" {
				t.Errorf("delete from %s: err = %v, want the no-delete trigger", table, err)
			}
			err = w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, "update "+qt+" set business_id = business_id where business_id = $1", w.A)
				if err == nil && tag.RowsAffected() != 1 {
					t.Errorf("update %s touched %d rows", table, tag.RowsAffected())
				}
				return err
			})
			if err != nil {
				t.Errorf("update %s: %v (only delete is forbidden)", table, err)
			}
		}
	})

	t.Run("a cash drawer of B pointing at an outlet of A is rejected by the composite FK", func(t *testing.T) {
		outletA := w.gen.Row(w.A, "outlets")["id"]
		err := w.run.Tx(ctx, w.B, func(ctx context.Context, tx pgx.Tx) error {
			cols, vals, err := w.gen.Values(ctx, tx, "cash_drawers", w.B)
			if err != nil {
				return err
			}
			for i, c := range cols {
				if c == "outlet_id" {
					vals[i] = outletA
				}
			}
			_, err = tx.Exec(ctx, dbtest.InsertSQL("cash_drawers", cols), vals...)
			return err
		})
		if pgCode(err) != "23503" {
			t.Fatalf("err = %v, want foreign key violation 23503", err)
		}
	})
}
