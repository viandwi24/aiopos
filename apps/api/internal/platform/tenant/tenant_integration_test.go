//go:build integration

package tenant_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pos/api/internal/platform/db"
	"pos/api/internal/platform/tenant"
)

func TestTxSeesOnlyItsBusiness(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	for _, b := range []uuid.UUID{w.A, w.B} {
		err := w.run.Tx(ctx, b, func(ctx context.Context, tx pgx.Tx) error {
			var id uuid.UUID
			if err := tx.QueryRow(ctx, "select id from businesses").Scan(&id); err != nil {
				return err
			}
			if id != b {
				t.Errorf("saw business %s inside tx of %s", id, b)
			}
			n, err := count(ctx, tx, "outlets")
			if err != nil || n != 1 {
				t.Errorf("outlets: %d, %v", n, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestWithoutBusinessNothingIsVisible(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	err := w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"businesses", "outlets", "orders", "audit_log"} {
			if n, err := count(ctx, tx, table); err != nil || n != 0 {
				t.Errorf("%s without a business: %d rows, %v", table, n, err)
			}
		}
		// A global table stays usable: that is what GlobalTx is for.
		if n, err := count(ctx, tx, "users"); err != nil || n == 0 {
			t.Errorf("users: %d rows, %v", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestContextDoesNotLeakToNextTransaction(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	// One connection only: the second transaction is guaranteed to reuse the first one's session.
	pool, err := db.OpenWith(ctx, w.db.URL, func(c *pgxpool.Config) { c.MaxConns = 1 })
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	run := tenant.New(pool)

	if err := run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var setting *string
		if err := tx.QueryRow(ctx, "select nullif(current_setting('app.business_id', true), '')").Scan(&setting); err != nil {
			return err
		}
		if setting != nil {
			t.Errorf("business %s leaked into the next transaction", *setting)
		}
		if n, err := count(ctx, tx, "businesses"); err != nil || n != 0 {
			t.Errorf("leaked rows: %d, %v", n, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Same after a failed transaction.
	boom := errors.New("boom")
	if err := run.Tx(ctx, w.B, func(ctx context.Context, tx pgx.Tx) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	_ = run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if n, _ := count(ctx, tx, "businesses"); n != 0 {
			t.Errorf("leaked %d rows after rollback", n)
		}
		return nil
	})
}

func TestErrorRollsBack(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	before := w.ownerCount(t, "categories", w.A)
	boom := errors.New("boom")
	err := w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "insert into categories (id, business_id, name) values ($1, $2, 'x')", uuid.New(), w.A); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if after := w.ownerCount(t, "categories", w.A); after != before {
		t.Fatalf("rows %d -> %d: the failed transaction was not rolled back", before, after)
	}
}

func TestCommitKeepsChanges(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	before := w.ownerCount(t, "categories", w.A)
	err := w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "insert into categories (id, business_id, name) values ($1, $2, 'x')", uuid.New(), w.A)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if after := w.ownerCount(t, "categories", w.A); after != before+1 {
		t.Fatalf("rows %d -> %d", before, after)
	}
}

func TestPanicRollsBackAndReleasesConnection(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	pool, err := db.OpenWith(ctx, w.db.URL, func(c *pgxpool.Config) { c.MaxConns = 1 })
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	run := tenant.New(pool)

	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic must propagate")
			}
		}()
		_ = run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
			_, _ = tx.Exec(ctx, "insert into categories (id, business_id, name) values ($1, $2, 'x')", uuid.New(), w.A)
			panic("handler bug")
		})
	}()
	// The single connection must be free again and the insert gone.
	if after := w.ownerCount(t, "categories", w.A); after != 1 {
		t.Fatalf("categories = %d, the panicking transaction was committed", after)
	}
	if err := run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error { return nil }); err != nil {
		t.Fatalf("connection not released after panic: %v", err)
	}
}

func TestNestedTxIsRejected(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	err := w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
		return w.run.Tx(ctx, w.B, func(ctx context.Context, tx pgx.Tx) error { return nil })
	})
	if !errors.Is(err, tenant.ErrNested) {
		t.Fatalf("err = %v, want ErrNested", err)
	}
	// Also for GlobalTx inside Tx.
	err = w.run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
		return w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error { return nil })
	})
	if !errors.Is(err, tenant.ErrNested) {
		t.Fatalf("err = %v, want ErrNested", err)
	}
}

func TestMissingBusiness(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	noop := func(ctx context.Context, tx pgx.Tx) error { t.Error("fn must not run"); return nil }
	if err := w.run.Tx(ctx, uuid.Nil, noop); !errors.Is(err, tenant.ErrMissingBusiness) {
		t.Errorf("Tx(nil): %v", err)
	}
	if err := w.run.ReadTx(ctx, uuid.Nil, noop); !errors.Is(err, tenant.ErrMissingBusiness) {
		t.Errorf("ReadTx(nil): %v", err)
	}
	if err := w.run.TxCtx(ctx, noop); !errors.Is(err, tenant.ErrMissingBusiness) {
		t.Errorf("TxCtx without business: %v", err)
	}
}

func TestTxCtxUsesBusinessFromContext(t *testing.T) {
	w := newWorld(t)
	ctx := tenant.WithBusiness(context.Background(), w.B)
	if id, ok := tenant.BusinessID(ctx); !ok || id != w.B {
		t.Fatalf("BusinessID = %v %v", id, ok)
	}
	err := w.run.TxCtx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, "select id from businesses").Scan(&id); err != nil {
			return err
		}
		if id != w.B {
			t.Errorf("saw %s", id)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestReadTxRefusesWrites(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	err := w.run.ReadTx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
		if n, err := count(ctx, tx, "outlets"); err != nil || n != 1 {
			t.Errorf("read in ReadTx: %d, %v", n, err)
		}
		_, err := tx.Exec(ctx, "insert into categories (id, business_id, name) values ($1, $2, 'x')", uuid.New(), w.A)
		return err
	})
	if pgCode(err) != "25006" { // read_only_sql_transaction
		t.Fatalf("err = %v, want read-only transaction error", err)
	}
}

func TestCancelledContextDoesNotLeakConnection(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	pool, err := db.OpenWith(ctx, w.db.URL, func(c *pgxpool.Config) { c.MaxConns = 1 })
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	run := tenant.New(pool)

	cctx, cancel := context.WithCancel(ctx)
	err = run.Tx(cctx, w.A, func(ctx context.Context, tx pgx.Tx) error {
		cancel()
		_, err := tx.Exec(ctx, "select 1")
		return err
	})
	if err == nil {
		t.Fatal("want an error from the cancelled context")
	}
	if err := run.Tx(ctx, w.A, func(ctx context.Context, tx pgx.Tx) error { return nil }); err != nil {
		t.Fatalf("connection stuck after cancel: %v", err)
	}
}
