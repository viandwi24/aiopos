package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/jackc/pgx/v5"
)

// Migrations are forward-only SQL files named NNNN_slug.sql (db/AGENTS.md). Each runs in its own
// transaction. The ledger stores a checksum, and a file that changed after it was applied stops
// the run: a merged migration is never edited, a new one is written instead.

var migrationName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// advisoryLockKey serialises concurrent starters (two instances booting together).
const advisoryLockKey int64 = 0x706f73_6d696772 // "pos" "migr"

// Migration is one file on disk.
type Migration struct {
	Version  string // "0001"
	Name     string // "initial"
	Path     string
	SQL      string
	Checksum string // sha256 hex of SQL
}

// LoadMigrations reads dir, sorted by version. Gaps and duplicates are errors.
func LoadMigrations(dir string) ([]Migration, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations dir: %w", err)
	}
	var out []Migration
	seen := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			if filepath.Ext(e.Name()) == ".sql" {
				return nil, fmt.Errorf("migration %q does not match NNNN_slug.sql", e.Name())
			}
			continue
		}
		if prev, dup := seen[m[1]]; dup {
			return nil, fmt.Errorf("migrations %q and %q share version %s", prev, e.Name(), m[1])
		}
		seen[m[1]] = e.Name()
		path := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", e.Name(), err)
		}
		sum := sha256.Sum256(b)
		out = append(out, Migration{Version: m[1], Name: m[2], Path: path, SQL: string(b), Checksum: hex.EncodeToString(sum[:])})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	for i, m := range out {
		if want := fmt.Sprintf("%04d", i+1); m.Version != want {
			return nil, fmt.Errorf("migration versions must be consecutive from 0001: expected %s, found %s", want, m.Version)
		}
	}
	return out, nil
}

// FindMigrationsDir looks for db/migrations from start upward, so it works from the repo root,
// apps/api and test packages alike.
func FindMigrationsDir(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		cand := filepath.Join(dir, "db", "migrations")
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("db/migrations not found above %s: set MIGRATIONS_DIR", start)
		}
		dir = parent
	}
}

// Migrate applies pending migrations using its own connection as the login role (the owner).
// It returns the versions it applied.
func Migrate(ctx context.Context, databaseURL, dir string, log *slog.Logger) ([]string, error) {
	migs, err := LoadMigrations(dir)
	if err != nil {
		return nil, err
	}
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("connect for migrations: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	if _, err := conn.Exec(ctx, "select pg_advisory_lock($1)", advisoryLockKey); err != nil {
		return nil, fmt.Errorf("take migration lock: %w", err)
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), "select pg_advisory_unlock($1)", advisoryLockKey) }()

	if _, err := conn.Exec(ctx, `create table if not exists schema_migrations (
		version text primary key,
		name text not null,
		checksum text not null,
		applied_at timestamptz not null default now())`); err != nil {
		return nil, fmt.Errorf("create schema_migrations: %w", err)
	}

	applied := map[string]string{}
	rows, err := conn.Query(ctx, "select version, checksum from schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	for rows.Next() {
		var v, sum string
		if err := rows.Scan(&v, &sum); err != nil {
			rows.Close()
			return nil, err
		}
		applied[v] = sum
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, m := range migs {
		known[m.Version] = true
	}
	for v := range applied {
		if !known[v] {
			return nil, fmt.Errorf("database has migration %s that is not in %s: this binary is older than the database", v, dir)
		}
	}

	var done []string
	for _, m := range migs {
		if sum, ok := applied[m.Version]; ok {
			if sum != m.Checksum {
				return done, fmt.Errorf("migration %s_%s was edited after it was applied; write a new migration instead", m.Version, m.Name)
			}
			continue
		}
		if err := applyOne(ctx, conn, m); err != nil {
			return done, err
		}
		done = append(done, m.Version)
		if log != nil {
			log.Info("migration applied", "migration", m.Version+"_"+m.Name)
		}
	}
	return done, nil
}

func applyOne(ctx context.Context, conn *pgx.Conn, m Migration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	// Simple protocol so one file may hold many statements.
	if _, err := tx.Exec(ctx, m.SQL, pgx.QueryExecModeSimpleProtocol); err != nil {
		return fmt.Errorf("migration %s_%s: %w", m.Version, m.Name, err)
	}
	if _, err := tx.Exec(ctx, "insert into schema_migrations (version, name, checksum) values ($1, $2, $3)",
		m.Version, m.Name, m.Checksum); err != nil {
		return fmt.Errorf("record migration %s: %w", m.Version, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migration %s: %w", m.Version, err)
	}
	return nil
}

// Pending reports how many migrations in dir are not yet applied, for /readyz. It reads through
// the runtime pool (read-only grant on schema_migrations).
func Pending(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, dir string) (int, error) {
	migs, err := LoadMigrations(dir)
	if err != nil {
		return 0, err
	}
	var n int
	if err := q.QueryRow(ctx, "select count(*) from schema_migrations").Scan(&n); err != nil {
		return 0, fmt.Errorf("count applied migrations: %w", err)
	}
	return len(migs) - n, nil
}
