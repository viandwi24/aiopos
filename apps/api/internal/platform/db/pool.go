// Package db opens the Postgres pool, applies migrations and holds platform-level stores.
// Business data access goes through the tenant package (tenant.Tx), never through the pool directly.
package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AppRole is the Postgres role the API runs as. It owns nothing and has no BYPASSRLS, so row level
// security applies to it. Migration 0002 creates it.
const AppRole = "pos_app"

// Open connects the pool. Every connection switches to AppRole before it is handed out; the
// login role from DATABASE_URL (usually the table owner) is only used to get in.
// Run Migrate first: the role must exist.
func Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	return OpenWith(ctx, databaseURL, nil)
}

// OpenWith is Open with a hook to adjust the pool config (tests use it for MaxConns = 1, to prove
// that one connection never carries a business over to the next transaction).
func OpenWith(ctx context.Context, databaseURL string, adjust func(*pgxpool.Config)) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		if _, err := c.Exec(ctx, "set role "+pgx.Identifier{AppRole}.Sanitize()); err != nil {
			return fmt.Errorf("set role %s: %w", AppRole, err)
		}
		return nil
	}
	if adjust != nil {
		adjust(cfg)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return pool, nil
}
