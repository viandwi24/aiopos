//go:build integration

package tenant_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/tenant"
)

// world is a migrated database with two businesses, A and B, each holding one row in every table.
type world struct {
	db   *dbtest.DB
	cat  *dbtest.Catalog
	gen  *dbtest.Generator
	run  *tenant.Runner
	A, B uuid.UUID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	d := dbtest.New(t)
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{db: d, cat: cat, gen: dbtest.NewGenerator(cat, nil), run: tenant.New(d.App), A: uuid.New(), B: uuid.New()}
	for _, b := range []uuid.UUID{w.A, w.B} {
		if err := w.gen.Seed(ctx, d.Owner, b); err != nil {
			t.Fatalf("seed business %s: %v", b, err)
		}
	}
	return w
}

// ownerCount counts the rows a business has in a table through the owner pool. It filters by the
// business itself: a superuser owner ignores RLS, a plain owner has the business set below.
func (w *world) ownerCount(t *testing.T, table string, business uuid.UUID) int {
	t.Helper()
	ctx := context.Background()
	tx, err := w.db.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", business.String()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow(ctx, "select count(*) from "+pgx.Identifier{table}.Sanitize()+" where "+pgx.Identifier{scopeColumn(table)}.Sanitize()+" = $1", business).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func count(ctx context.Context, tx pgx.Tx, table string) (int, error) {
	var n int
	err := tx.QueryRow(ctx, "select count(*) from "+pgx.Identifier{table}.Sanitize()).Scan(&n)
	return n, err
}

func scopeColumn(table string) string {
	if table == "businesses" {
		return "id"
	}
	return "business_id"
}

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}
