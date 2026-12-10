//go:build integration

package db_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"pos/api/internal/platform/db"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/httpx"
)

func migrationsDir(t *testing.T) string {
	t.Helper()
	d, err := db.FindMigrationsDir(".")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestMigrateOnEmptyDatabaseIsIdempotent(t *testing.T) {
	d := dbtest.New(t) // already applied once
	ctx := context.Background()

	again, err := db.Migrate(ctx, d.URL, migrationsDir(t), nil)
	if err != nil || len(again) != 0 {
		t.Fatalf("second run applied %v, err %v", again, err)
	}
	pending, err := db.Pending(ctx, d.App, migrationsDir(t))
	if err != nil || pending != 0 {
		t.Fatalf("pending %d err %v", pending, err)
	}
	var version string
	if err := d.Owner.QueryRow(ctx, "show server_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(version, "18") {
		t.Fatalf("integration tests must run on PostgreSQL 18, got %s", version)
	}
}

func TestMigrateStopsWhenAppliedFileWasEdited(t *testing.T) {
	d := dbtest.New(t)
	dir := t.TempDir()
	src := migrationsDir(t)
	entries, _ := os.ReadDir(src)
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(src, e.Name()))
		if e.Name() == "0003_platform.sql" {
			b = append(b, []byte("\n-- edited after merge\n")...)
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, err := db.Migrate(context.Background(), d.URL, dir, nil)
	if err == nil || !strings.Contains(err.Error(), "edited after it was applied") {
		t.Fatalf("got %v", err)
	}
}

func TestMigrateRefusesDatabaseNewerThanBinary(t *testing.T) {
	d := dbtest.New(t)
	dir := t.TempDir()
	b, _ := os.ReadFile(filepath.Join(migrationsDir(t), "0001_schema.sql"))
	if err := os.WriteFile(filepath.Join(dir, "0001_schema.sql"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(context.Background(), d.URL, dir, nil); err == nil {
		t.Fatal("an older binary must not run against a newer database")
	}
}

func TestConcurrentMigrationRunsAreSerialised(t *testing.T) {
	admin := dbtest.New(t)
	// A second empty database would be ideal; here: many runs against an already migrated one
	// must still be no-ops and never deadlock.
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := db.Migrate(context.Background(), admin.URL, migrationsDir(t), nil)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestAppRoleIsSubjectToRLSAndCannotEditTheLedger(t *testing.T) {
	d := dbtest.New(t)
	ctx := context.Background()

	var super, bypass bool
	if err := d.App.QueryRow(ctx,
		"select rolsuper, rolbypassrls from pg_roles where rolname = current_user").Scan(&super, &bypass); err != nil {
		t.Fatal(err)
	}
	if super || bypass {
		t.Fatalf("runtime role must not bypass RLS (super=%v bypassrls=%v)", super, bypass)
	}
	var cu string
	_ = d.App.QueryRow(ctx, "select current_user").Scan(&cu)
	if cu != db.AppRole {
		t.Fatalf("pool runs as %s, want %s", cu, db.AppRole)
	}

	// Without app.business_id set, a tenant table is invisible and not writable.
	var n int
	if err := d.App.QueryRow(ctx, "select count(*) from outlets").Scan(&n); err != nil || n != 0 {
		t.Fatalf("count %d err %v", n, err)
	}
	if _, err := d.App.Exec(ctx, "delete from schema_migrations"); err == nil {
		t.Fatal("pos_app must not modify schema_migrations")
	}
}

func TestIdempotencyStoreInPostgres(t *testing.T) {
	d := dbtest.New(t)
	s := &db.IdempotencyStore{Pool: d.App}
	ctx := context.Background()
	const key = "0197b3a0-0000-7000-8000-000000000001"

	if o, _, err := s.Begin(ctx, "scope-a", key, []byte("fp")); err != nil || o != httpx.OutcomeNew {
		t.Fatalf("first: %v %v", o, err)
	}
	if o, _, _ := s.Begin(ctx, "scope-a", key, []byte("fp")); o != httpx.OutcomeInProgress {
		t.Fatalf("while running: %v", o)
	}
	if o, _, _ := s.Begin(ctx, "scope-a", key, []byte("other")); o != httpx.OutcomeMismatch {
		t.Fatalf("different request: %v", o)
	}
	resp := httpx.StoredResponse{Status: http.StatusCreated, Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"id":1}`)}
	if err := s.Complete(ctx, "scope-a", key, resp); err != nil {
		t.Fatal(err)
	}
	o, got, err := s.Begin(ctx, "scope-a", key, []byte("fp"))
	if err != nil || o != httpx.OutcomeReplay || got.Status != 201 || string(got.Body) != `{"id":1}` || got.Headers["Content-Type"] != "application/json" {
		t.Fatalf("replay: %v %+v %v", o, got, err)
	}
	// Another caller with the same key owns a different row.
	if o, _, _ := s.Begin(ctx, "scope-b", key, []byte("fp")); o != httpx.OutcomeNew {
		t.Fatalf("other scope: %v", o)
	}

	// Release frees an unfinished key but never deletes a finished result.
	_ = s.Release(ctx, "scope-b", key)
	if o, _, _ := s.Begin(ctx, "scope-b", key, []byte("fp")); o != httpx.OutcomeNew {
		t.Fatalf("after release: %v", o)
	}
	_ = s.Release(ctx, "scope-a", key)
	if o, _, _ := s.Begin(ctx, "scope-a", key, []byte("fp")); o != httpx.OutcomeReplay {
		t.Fatalf("finished result must survive Release: %v", o)
	}
}

func TestIdempotencyStoreExpiryAndStaleLock(t *testing.T) {
	d := dbtest.New(t)
	s := &db.IdempotencyStore{Pool: d.App}
	ctx := context.Background()
	const key = "0197b3a0-0000-7000-8000-000000000002"

	_, _, _ = s.Begin(ctx, "s", key, []byte("fp"))
	if _, err := d.Owner.Exec(ctx, "update idempotency_keys set locked_at = now() - interval '2 minutes'"); err != nil {
		t.Fatal(err)
	}
	if o, _, _ := s.Begin(ctx, "s", key, []byte("fp")); o != httpx.OutcomeNew {
		t.Fatalf("stale lock: %v", o)
	}

	_ = s.Complete(ctx, "s", key, httpx.StoredResponse{Status: 200, Body: []byte("{}")})
	if _, err := d.Owner.Exec(ctx, "update idempotency_keys set created_at = now() - interval '25 hours'"); err != nil {
		t.Fatal(err)
	}
	if o, _, _ := s.Begin(ctx, "s", key, []byte("different")); o != httpx.OutcomeNew {
		t.Fatalf("expired key must be reusable: %v", o)
	}
	_ = s.Complete(ctx, "s", key, httpx.StoredResponse{Status: 200})
	_, _ = d.Owner.Exec(ctx, "update idempotency_keys set created_at = now() - interval '30 hours'")
	n, err := s.PurgeExpired(ctx)
	if err != nil || n != 1 {
		t.Fatalf("purge %d %v", n, err)
	}
}

// Roles belong to the cluster, not to a database, so the per-database migration lock does not
// serialise them: two databases migrating at once (parallel test packages, a fresh CI service
// container) can both see "no such role". The role blocks of 0003 must survive that race. The test
// runs those blocks, under a scratch role name, from many connections at the same instant.
func TestRoleSetupSurvivesConcurrentFirstMigrations(t *testing.T) {
	admin := dbtest.New(t)
	ctx := context.Background()
	src, err := os.ReadFile(filepath.Join(migrationsDir(t), "0003_platform.sql"))
	if err != nil {
		t.Fatal(err)
	}
	end := strings.Index(string(src), "create table idempotency_keys")
	if end < 0 {
		t.Fatal("0003_platform.sql changed shape: role blocks must come before the first table")
	}
	role := "pos_race_" + randSuffix()
	blocks := strings.ReplaceAll(string(src)[:end], "pos_app", role)
	t.Cleanup(func() { admin.Owner.Exec(context.Background(), "drop role if exists "+role) })

	const n = 12
	start := make(chan struct{})
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			conn, err := admin.Owner.Acquire(ctx)
			if err != nil {
				errs <- err
				return
			}
			defer conn.Release()
			<-start
			_, err = conn.Exec(ctx, blocks)
			errs <- err
		}()
	}
	close(start)
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("role setup failed under concurrency: %v", err)
		}
	}
	var n2 int
	if err := admin.Owner.QueryRow(ctx, "select count(*) from pg_roles where rolname = $1", role).Scan(&n2); err != nil || n2 != 1 {
		t.Fatalf("role count %d err %v", n2, err)
	}
}

func randSuffix() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
