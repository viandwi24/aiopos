//go:build integration

package db_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"pos/api/internal/platform/db"
	"pos/api/internal/platform/dbtest"
)

// Tests of 0017_rights_history_fixes.sql: the re-backfill of membership_rights_history, the trigger
// of membership_outlets on update, and the approval key of order_discounts.

const fix0017 = "0017_rights_history_fixes.sql"

// copyMigrations copies the migration files whose version is below `below` into dir.
func copyMigrations(t *testing.T, dir, below string) {
	t.Helper()
	src := migrationsDir(t)
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") || name[:4] >= below {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// inBusiness runs f in a transaction of conn's own role with app.business_id set, the way a
// non-superuser owner has to work once row level security is forced.
func inBusiness(t *testing.T, pool *pgxpool.Pool, biz uuid.UUID, f func(pgx.Tx) error) {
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
	if err := f(tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// The owner of the tables on a managed Postgres is not a superuser, so FORCE ROW LEVEL SECURITY
// applies to it during migrations too. 0014's backfill then saw no member; 0017 must fill the gap.
// The whole chain runs as such an owner: 0001..0013, members created, 0014..0016, then 0017.
func TestRightsHistoryBackfillAsNonSuperuserOwner(t *testing.T) {
	dbtest.New(t) // skips without DATABASE_URL; also makes sure role pos_app exists
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	var super bool
	if err := admin.QueryRow(ctx, "select rolsuper from pg_roles where rolname = current_user").Scan(&super); err != nil || !super {
		t.Skipf("DATABASE_URL is not a superuser (%v); cannot set up a non-superuser owner", err)
	}

	suffix := randSuffix()
	role, name, password := "pos_owner_"+suffix, "pos_nsu_"+suffix, "pw-"+suffix
	for _, q := range []string{
		"create role " + role + " login nosuperuser nocreatedb nocreaterole nobypassrls password '" + password + "'",
		// 0003 grants pos_app to the migrating role; only a holder of ADMIN on pos_app may do that.
		"grant pos_app to " + role + " with admin option",
		"create database " + name + " owner " + role,
	} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), os.Getenv("DATABASE_URL"))
		if err != nil {
			return
		}
		defer c.Close(context.Background())
		c.Exec(context.Background(), "drop database if exists "+name+" with (force)") //nolint:errcheck
		c.Exec(context.Background(), "drop role if exists "+role)                     //nolint:errcheck
	})

	u, err := url.Parse(os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(role, password)
	u.Path = "/" + name
	ownerURL := u.String()

	dir := t.TempDir()
	migrate := func(below string) {
		t.Helper()
		copyMigrations(t, dir, below)
		if _, err := db.Migrate(ctx, ownerURL, dir, nil); err != nil {
			t.Fatalf("migrate below %s as a non-superuser owner: %v", below, err)
		}
	}
	migrate("0014")

	pool, err := pgxpool.New(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	biz, user := uuid.New(), uuid.New()
	outA, outB := uuid.New(), uuid.New()
	owner, cashier := uuid.New(), uuid.New()
	inBusiness(t, pool, biz, func(tx pgx.Tx) error {
		for _, s := range []struct {
			q    string
			args []any
		}{
			{`insert into users (id, phone, password_hash, full_name) values ($1, $2, 'x', 'Pemilik')`, []any{user, "0812" + suffix[:8]}},
			{`insert into businesses (id, name, business_type, created_by) values ($1, 'Kopi', 'fnb', $2)`, []any{biz, user}},
			{`insert into outlets (id, business_id, code, name) values ($1, $3, 'AA', 'A'), ($2, $3, 'BB', 'B')`, []any{outA, outB, biz}},
			{`insert into memberships (id, business_id, user_id, display_name, role) values ($1, $2, $3, 'Pemilik', 'owner')`, []any{owner, biz, user}},
			{`insert into memberships (id, business_id, display_name, role, all_outlets) values ($1, $2, 'Kasir', 'cashier', false)`, []any{cashier, biz}},
			{`insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, []any{biz, cashier, outB}},
		} {
			if _, err := tx.Exec(ctx, s.q, s.args...); err != nil {
				return err
			}
		}
		return nil
	})

	history := func() map[uuid.UUID][]uuid.UUID {
		got := map[uuid.UUID][]uuid.UUID{}
		inBusiness(t, pool, biz, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `select membership_id, outlet_ids from membership_rights_history where business_id = $1`, biz)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var m uuid.UUID
				var o []uuid.UUID
				if err := rows.Scan(&m, &o); err != nil {
					return err
				}
				if _, dup := got[m]; dup {
					t.Errorf("membership %s has more than one history row", m)
				}
				got[m] = o
			}
			return rows.Err()
		})
		return got
	}

	migrate("0017")
	if h := history(); len(h) != 0 {
		// If this fails, 0014 did see the members: the bug 0017 fixes is not reproduced here.
		t.Fatalf("0014 as a non-superuser owner was expected to backfill nothing, got %v", h)
	}

	// A discount that names an approval that does not exist: 0017 must not fail on it, and must
	// leave the new key NOT VALID instead of validating it.
	cat, err := dbtest.LoadCatalog(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	gen := dbtest.NewGenerator(cat, nil)
	orphanBiz := uuid.New() // the generator makes its own business and parents
	inBusiness(t, pool, orphanBiz, func(tx pgx.Tx) error {
		cols, vals, err := gen.Values(ctx, tx, "order_discounts", orphanBiz)
		if err != nil {
			return err
		}
		cols, vals = setColumn(cols, vals, "approval_id", uuid.New())
		_, err = tx.Exec(ctx, dbtest.InsertSQL("order_discounts", cols), vals...)
		return err
	})

	migrate("9999")
	members := 0
	inBusiness(t, pool, biz, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from memberships where business_id = $1`, biz).Scan(&members)
	})
	h := history()
	// The generator may have added a member for the discount; the trigger recorded that one.
	if len(h) != members || len(h[owner]) != 0 || !slices.Equal(h[cashier], []uuid.UUID{outB}) {
		t.Fatalf("history after 0017 = %v for %d members, want every member, the cashier with outlet B", h, members)
	}

	var forced []string
	if err := pool.QueryRow(ctx, `select coalesce(array_agg(relname::text order by relname), '{}') from pg_class
		where relname in ('memberships', 'membership_outlets', 'audit_log', 'membership_rights_history', 'order_discounts', 'approvals')
		  and relforcerowsecurity`).Scan(&forced); err != nil {
		t.Fatal(err)
	}
	if len(forced) != 6 {
		t.Fatalf("FORCE ROW LEVEL SECURITY is back on only for %v", forced)
	}
	var valid bool
	if err := pool.QueryRow(ctx, `select convalidated from pg_constraint where conname = 'order_discounts_approval_fkey'`).Scan(&valid); err != nil {
		t.Fatal(err)
	}
	if valid {
		t.Fatal("the key was validated although a discount names a missing approval")
	}

	// The file is safe to run again: no second history row, no error.
	src, err := os.ReadFile(filepath.Join(migrationsDir(t), fix0017))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(src)); err != nil {
		t.Fatalf("running 0017 again: %v", err)
	}
	if h := history(); len(h) != members {
		t.Fatalf("history after a second run = %v", h)
	}
}

func setColumn(cols []string, vals []any, col string, v any) ([]string, []any) {
	if i := slices.Index(cols, col); i >= 0 {
		vals[i] = v
		return cols, vals
	}
	return append(cols, col), append(vals, v)
}

// A grant moved to another outlet by an update is in the history, like an insert or a delete.
func TestRightsHistoryFollowsOutletUpdate(t *testing.T) {
	d := dbtest.New(t)
	ctx := context.Background()
	biz, user, outA, outB, m := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, s := range []struct {
		q    string
		args []any
	}{
		{`insert into users (id, phone, password_hash, full_name) values ($1, $2, 'x', 'P')`, []any{user, "0813" + randSuffix()[:8]}},
		{`insert into businesses (id, name, business_type, created_by) values ($1, 'Kopi', 'fnb', $2)`, []any{biz, user}},
		{`insert into outlets (id, business_id, code, name) values ($1, $3, 'AA', 'A'), ($2, $3, 'BB', 'B')`, []any{outA, outB, biz}},
		{`insert into memberships (id, business_id, display_name, role, all_outlets) values ($1, $2, 'Kasir', 'cashier', false)`, []any{m, biz}},
		{`insert into membership_outlets (business_id, membership_id, outlet_id) values ($1, $2, $3)`, []any{biz, m, outA}},
		{`update membership_outlets set outlet_id = $3 where business_id = $1 and membership_id = $2`, []any{biz, m, outB}},
	} {
		if _, err := d.Owner.Exec(ctx, s.q, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	var last []uuid.UUID
	var n int
	if err := d.Owner.QueryRow(ctx, `select (select count(*) from membership_rights_history where membership_id = $1),
		(select outlet_ids from membership_rights_history where membership_id = $1 order by seq desc limit 1)`, m).Scan(&n, &last); err != nil {
		t.Fatal(err)
	}
	// Insert of the membership, insert of the grant, update of the grant.
	if n != 3 || !slices.Equal(last, []uuid.UUID{outB}) {
		t.Fatalf("history rows = %d, last outlet_ids = %v; want 3 and [%s]", n, last, outB)
	}
}

// A discount can only name an approval of its own business that exists; none is fine.
func TestOrderDiscountApprovalKey(t *testing.T) {
	d := dbtest.New(t)
	ctx := context.Background()
	var valid bool
	if err := d.Owner.QueryRow(ctx, `select convalidated from pg_constraint where conname = 'order_discounts_approval_fkey'`).Scan(&valid); err != nil || !valid {
		t.Fatalf("order_discounts_approval_fkey validated = %v (err %v); a fresh database has no orphans", valid, err)
	}
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	gen := dbtest.NewGenerator(cat, nil)
	biz, other := uuid.New(), uuid.New()
	approvals := map[uuid.UUID]uuid.UUID{}
	for _, b := range []uuid.UUID{biz, other} {
		inBusiness(t, d.Owner, b, func(tx pgx.Tx) error {
			cols, vals, err := gen.Values(ctx, tx, "approvals", b)
			if err != nil {
				return err
			}
			id := uuid.New()
			cols, vals = setColumn(cols, vals, "id", id)
			approvals[b] = id
			_, err = tx.Exec(ctx, dbtest.InsertSQL("approvals", cols), vals...)
			return err
		})
	}
	approvalOf := func(b uuid.UUID) uuid.UUID { return approvals[b] }
	try := func(approval any) error {
		tx, err := d.Owner.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err != nil {
			t.Fatal(err)
		}
		cols, vals, err := gen.Values(ctx, tx, "order_discounts", biz)
		if err != nil {
			t.Fatal(err)
		}
		cols, vals = setColumn(cols, vals, "id", uuid.New())
		cols, vals = setColumn(cols, vals, "approval_id", approval)
		if _, err = tx.Exec(ctx, dbtest.InsertSQL("order_discounts", cols), vals...); err != nil {
			return err
		}
		return tx.Commit(ctx) // the generator's parents stay for the next attempt
	}
	fk := func(err error) bool {
		var pg *pgconn.PgError
		return errors.As(err, &pg) && pg.Code == "23503" && pg.ConstraintName == "order_discounts_approval_fkey"
	}
	if err := try(nil); err != nil {
		t.Fatalf("a discount without approval: %v", err)
	}
	if err := try(approvalOf(biz)); err != nil {
		t.Fatalf("a discount with an approval of its business: %v", err)
	}
	if err := try(uuid.New()); !fk(err) {
		t.Fatalf("an unknown approval id: %v, want a foreign key violation", err)
	}
	if err := try(approvalOf(other)); !fk(err) {
		t.Fatalf("an approval of another business: %v, want a foreign key violation", err)
	}
}
