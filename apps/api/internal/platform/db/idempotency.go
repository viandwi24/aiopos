package db

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pos/api/internal/platform/httpx"
)

// IdempotencyStore keeps Idempotency-Key results in Postgres (table idempotency_keys), so every
// API instance sees the same results and they survive restarts.
type IdempotencyStore struct {
	Pool *pgxpool.Pool
}

var _ httpx.IdempotencyStore = (*IdempotencyStore)(nil)

func (s *IdempotencyStore) Begin(ctx context.Context, scope, key string, fp []byte) (httpx.Outcome, *httpx.StoredResponse, error) {
	ttl := httpx.IdempotencyTTL.Seconds()
	stale := httpx.IdempotencyStaleAfter.Seconds()

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, nil, fmt.Errorf("begin idempotency: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	// Expired rows for this key are dropped first, so a key can be reused after 24 hours.
	if _, err := tx.Exec(ctx,
		"delete from idempotency_keys where scope = $1 and key = $2 and created_at < now() - make_interval(secs => $3)",
		scope, key, ttl); err != nil {
		return 0, nil, fmt.Errorf("expire idempotency key: %w", err)
	}
	tag, err := tx.Exec(ctx,
		"insert into idempotency_keys (scope, key, request_hash) values ($1, $2, $3) on conflict do nothing",
		scope, key, fp)
	if err != nil {
		return 0, nil, fmt.Errorf("insert idempotency key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return httpx.OutcomeNew, nil, tx.Commit(ctx)
	}

	var (
		hash        []byte
		completed   bool
		lockedStale bool
		status      *int32
		headers     []byte
		body        []byte
	)
	err = tx.QueryRow(ctx, `select request_hash, completed_at is not null,
			locked_at < now() - make_interval(secs => $3), status, response_headers, response_body
		from idempotency_keys where scope = $1 and key = $2 for update`, scope, key, stale).
		Scan(&hash, &completed, &lockedStale, &status, &headers, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, errors.New("idempotency key vanished during begin; retry")
	}
	if err != nil {
		return 0, nil, fmt.Errorf("read idempotency key: %w", err)
	}

	switch {
	case !bytes.Equal(hash, fp):
		return httpx.OutcomeMismatch, nil, tx.Commit(ctx)
	case completed:
		resp := &httpx.StoredResponse{Body: body, Headers: map[string]string{}}
		if status != nil {
			resp.Status = int(*status)
		}
		if len(headers) > 0 {
			if err := json.Unmarshal(headers, &resp.Headers); err != nil {
				return 0, nil, fmt.Errorf("decode stored headers: %w", err)
			}
		}
		return httpx.OutcomeReplay, resp, tx.Commit(ctx)
	case lockedStale:
		if _, err := tx.Exec(ctx, "update idempotency_keys set locked_at = now() where scope = $1 and key = $2", scope, key); err != nil {
			return 0, nil, fmt.Errorf("take over idempotency key: %w", err)
		}
		return httpx.OutcomeNew, nil, tx.Commit(ctx)
	default:
		return httpx.OutcomeInProgress, nil, tx.Commit(ctx)
	}
}

func (s *IdempotencyStore) Complete(ctx context.Context, scope, key string, resp httpx.StoredResponse) error {
	headers, err := json.Marshal(resp.Headers)
	if err != nil {
		return err
	}
	if _, err := s.Pool.Exec(ctx, `update idempotency_keys
		set completed_at = now(), status = $3, response_headers = $4, response_body = $5
		where scope = $1 and key = $2`, scope, key, int32(resp.Status), headers, resp.Body); err != nil {
		return fmt.Errorf("complete idempotency key: %w", err)
	}
	return nil
}

func (s *IdempotencyStore) Release(ctx context.Context, scope, key string) error {
	if _, err := s.Pool.Exec(ctx,
		"delete from idempotency_keys where scope = $1 and key = $2 and completed_at is null", scope, key); err != nil {
		return fmt.Errorf("release idempotency key: %w", err)
	}
	return nil
}

// PurgeExpired removes rows older than the retention. A job calls it; Begin only cleans its own key.
func (s *IdempotencyStore) PurgeExpired(ctx context.Context) (int64, error) {
	tag, err := s.Pool.Exec(ctx, "delete from idempotency_keys where created_at < now() - make_interval(secs => $1)",
		(httpx.IdempotencyTTL + time.Hour).Seconds())
	if err != nil {
		return 0, fmt.Errorf("purge idempotency keys: %w", err)
	}
	return tag.RowsAffected(), nil
}
