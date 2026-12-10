// Package dbtest gives integration tests a fresh, fully migrated Postgres database per test.
// It needs DATABASE_URL pointing at a role that may create databases (compose.yaml's `pos` does).
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pos/api/internal/platform/db"
)

// DB is one throwaway database.
type DB struct {
	// URL connects as the owner (what migrations use).
	URL string
	// Owner is a pool as the owner; it bypasses RLS if the owner is a superuser. Use it only to
	// set up fixtures or to prove that RLS is what protects the data.
	Owner *pgxpool.Pool
	// App is the runtime pool: role pos_app, RLS applies. Business code is tested against this.
	App *pgxpool.Pool
}

// New creates the database, applies every migration and drops everything when the test ends.
// Without DATABASE_URL the test is skipped, unless CI is set, where it fails: a skipped
// integration test must never look like a green one.
func New(t testing.TB) *DB {
	t.Helper()
	admin := os.Getenv("DATABASE_URL")
	if admin == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("DATABASE_URL is required in CI for integration tests")
		}
		t.Skip("DATABASE_URL not set; start Postgres 18 (docker compose up -d postgres) to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	name := "pos_test_" + randHex(6)
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("connect to DATABASE_URL: %v", err)
	}
	if _, err := conn.Exec(ctx, "create database "+pgx.Identifier{name}.Sanitize()); err != nil {
		conn.Close(ctx)
		t.Fatalf("create database: %v", err)
	}
	conn.Close(ctx)

	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	d := &DB{URL: u.String()}

	t.Cleanup(func() {
		if d.App != nil {
			d.App.Close()
		}
		if d.Owner != nil {
			d.Owner.Close()
		}
		c, err := pgx.Connect(context.Background(), admin)
		if err != nil {
			t.Logf("cleanup connect: %v", err)
			return
		}
		defer c.Close(context.Background())
		if _, err := c.Exec(context.Background(), "drop database if exists "+pgx.Identifier{name}.Sanitize()+" with (force)"); err != nil {
			t.Logf("drop %s: %v", name, err)
		}
	})

	dir, err := db.FindMigrationsDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(ctx, d.URL, dir, nil); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if d.Owner, err = pgxpool.New(ctx, d.URL); err != nil {
		t.Fatal(err)
	}
	if d.App, err = db.Open(ctx, d.URL); err != nil {
		t.Fatal(err)
	}
	return d
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("rand: %v", err))
	}
	return hex.EncodeToString(b)
}
