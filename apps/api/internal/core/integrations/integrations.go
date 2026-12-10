// Package integrations holds API keys for the public API and outgoing webhooks of a business
// (docs/specs/public-api.md). Keys are found by the hash of the key, webhooks are queued from the
// outbox events and sent by a job; every row lives under row level security and every query runs in
// tenant.Tx, the business coming from the key row or the signed-in member, never from a request.
package integrations

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/integrations/api"
	"pos/api/internal/core/integrations/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Options tunes the service. SecretKey is required: webhook secrets are encrypted with a key derived from it.
type Options struct {
	// SecretKey is the key material of webhook secrets (WEBHOOK_SECRET, a secret of its own, never SESSION_SECRET).
	// It is never stored and never logged. Empty: webhooks are not configured (creating or rotating one is refused
	// with webhooks_not_configured; API keys still work).
	SecretKey []byte
	// SecretKeyID names SecretKey inside every sealed secret (WEBHOOK_SECRET_KEY_ID, default "k1").
	SecretKeyID string
	// OldKeys are earlier keys by id (WEBHOOK_SECRET_OLD_KEYS): secrets sealed with them still open, new ones are
	// always sealed with SecretKey.
	OldKeys map[string][]byte
	// AllowLocal lets webhooks call http://localhost and loopback addresses. Development only.
	AllowLocal bool
	Now        func() time.Time
	Log        *slog.Logger
	// HTTPClient replaces the guarded client (tests only). Nil builds the client that refuses private addresses.
	HTTPClient *http.Client
}

// Service implements api.Admin, api.Authenticator and the webhook delivery job.
type Service struct {
	run     *tenant.Runner
	opt     Options
	aeads   map[string]cipher.AEAD // by key id
	client  *http.Client
	limiter *keyLimiter
	audited *auditThrottle
	misses  *missLimiter
}

var (
	_ api.Admin         = (*Service)(nil)
	_ api.Authenticator = (*Service)(nil)
)

// New builds the service.
func New(run *tenant.Runner, opt Options) (*Service, error) {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	if opt.SecretKeyID == "" {
		opt.SecretKeyID = "k1"
	}
	if len(opt.SecretKeyID) > 32 {
		return nil, errors.New("integrations: secret key id is too long")
	}
	aeads := map[string]cipher.AEAD{}
	keys := map[string][]byte{}
	for id, k := range opt.OldKeys {
		keys[id] = k
	}
	if len(opt.SecretKey) > 0 {
		if _, dup := keys[opt.SecretKeyID]; dup {
			return nil, errors.New("integrations: an old key repeats the id of the current key")
		}
		keys[opt.SecretKeyID] = opt.SecretKey
	}
	for id, k := range keys {
		m := hmac.New(sha256.New, k)
		m.Write([]byte("integrations:webhook-secret:v1"))
		block, err := aes.NewCipher(m.Sum(nil))
		if err != nil {
			return nil, fmt.Errorf("integrations: cipher: %w", err)
		}
		if aeads[id], err = cipher.NewGCM(block); err != nil {
			return nil, fmt.Errorf("integrations: gcm: %w", err)
		}
	}
	client := opt.HTTPClient
	if client == nil {
		client = newGuardedClient(opt.AllowLocal)
	}
	return &Service{run: run, opt: opt, aeads: aeads, client: client, limiter: newKeyLimiter(opt.Now), audited: newAuditThrottle(opt.Now), misses: newMissLimiter(opt.Now)}, nil
}

func (s *Service) now() time.Time { return s.opt.Now().UTC() }

// tx runs fn in a tenant transaction of the business.
func (s *Service) tx(ctx context.Context, businessID uuid.UUID, fn func(ctx context.Context, q *store.Queries) error) error {
	return s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error { return fn(ctx, store.New(tx)) })
}

func newID() (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("integrations: new id: %w", err)
	}
	return id, nil
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func intPtr(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int32)
	return &n
}

// audit writes an entry of the business audit log in the transaction of q. by may be zero (the system).
func audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action, targetType string, target uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("audit %s data: %w", action, err)
	}
	_, err = q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: nullUUID(by.MembershipID), ActorUserID: nullUUID(by.UserID),
		Action: action, TargetType: pgText(targetType), TargetID: nullUUID(target), Data: raw,
	})
	if err != nil {
		return fmt.Errorf("audit %s: %w", action, err)
	}
	return nil
}

func notFound(err error, target *apperr.Error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return target
	}
	return err
}

// auditThrottle lets a rejected key write one audit entry per reason and minute, so a loop of bad calls
// cannot fill the audit log.
type auditThrottle struct {
	mu   sync.Mutex
	now  func() time.Time
	last map[string]time.Time
}

func newAuditThrottle(now func() time.Time) *auditThrottle {
	return &auditThrottle{now: now, last: map[string]time.Time{}}
}

func (t *auditThrottle) allow(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if len(t.last) > 5000 {
		for k, at := range t.last {
			if now.Sub(at) > time.Minute {
				delete(t.last, k)
			}
		}
	}
	if at, ok := t.last[key]; ok && now.Sub(at) < time.Minute {
		return false
	}
	t.last[key] = now
	return true
}
