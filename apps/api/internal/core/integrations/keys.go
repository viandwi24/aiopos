package integrations

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/integrations/api"
	"pos/api/internal/core/integrations/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

func keyOf(k store.ApiKey) api.Key {
	return api.Key{ID: k.ID, Name: k.Name, Prefix: k.Prefix, Scopes: k.Scopes, RateLimitPerMin: int(k.RateLimitPerMin),
		CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt, RevokedAt: k.RevokedAt}
}

// ListKeys implements api.Admin.
func (s *Service) ListKeys(ctx context.Context, businessID uuid.UUID) ([]api.Key, error) {
	var out []api.Key
	err := s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		rows, err := q.ListAPIKeys(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list api keys: %w", err)
		}
		out = make([]api.Key, 0, len(rows))
		for _, r := range rows {
			out = append(out, keyOf(r))
		}
		return nil
	})
	return out, err
}

// CreateKey implements api.Admin. The key is returned once; only its hash is stored.
func (s *Service) CreateKey(ctx context.Context, businessID uuid.UUID, in api.KeyInput, by api.Actor) (api.NewKey, error) {
	name := strings.TrimSpace(in.Name)
	if n := len([]rune(name)); n < 1 || n > api.MaxNameLen {
		return api.NewKey{}, api.ErrValidation.WithDetail("Nama kunci 1 sampai %d karakter.", api.MaxNameLen).WithField("name", "length", "Isi nama kunci")
	}
	scopes, err := cleanScopes(in.Scopes)
	if err != nil {
		return api.NewKey{}, err
	}
	limit := in.RateLimitPerMin
	if limit == 0 {
		limit = api.DefaultRateLimit
	}
	if limit < api.MinRateLimit || limit > api.MaxRateLimit {
		return api.NewKey{}, api.ErrValidation.WithDetail("Batas permintaan per menit %d sampai %d.", api.MinRateLimit, api.MaxRateLimit).
			WithField("rate_limit_per_min", "range", "Di luar batas")
	}
	id, err := newID()
	if err != nil {
		return api.NewKey{}, err
	}
	key, prefix, hash := auth.NewAPIKey()
	var out api.NewKey
	err = s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		n, err := q.CountActiveAPIKeys(ctx, businessID)
		if err != nil {
			return fmt.Errorf("count api keys: %w", err)
		}
		if n >= api.MaxActiveKeys {
			return api.ErrLimitReached.WithDetail("Paling banyak %d kunci aktif. Cabut kunci yang tidak dipakai dulu.", api.MaxActiveKeys)
		}
		row, err := q.InsertAPIKey(ctx, store.InsertAPIKeyParams{ID: id, BusinessID: businessID, Name: name, Prefix: prefix,
			KeyHash: hash, Scopes: scopes, RateLimitPerMin: int32(limit), CreatedBy: nullUUID(by.MembershipID)})
		if err != nil {
			return fmt.Errorf("insert api key: %w", err)
		}
		out = api.NewKey{Key: keyOf(row), Secret: key}
		return audit(ctx, q, businessID, by, api.AuditKeyCreated, api.TargetKey, id,
			map[string]any{"name": name, "prefix": prefix, "scopes": scopes, "rate_limit_per_min": limit})
	})
	return out, err
}

func cleanScopes(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, api.ErrValidation.WithDetail("Pilih minimal satu scope.").WithField("scopes", "required", "Pilih minimal satu")
	}
	out := make([]string, 0, len(in))
	for _, sc := range in {
		if !api.ValidScope(sc) {
			return nil, api.ErrScopeUnknown.WithDetail("Scope %q tidak dikenal.", sc).WithField("scopes", "unknown", sc)
		}
		if !slices.Contains(out, sc) {
			out = append(out, sc)
		}
	}
	slices.Sort(out)
	return out, nil
}

// RevokeKey implements api.Admin.
func (s *Service) RevokeKey(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.Key, error) {
	var out api.Key
	err := s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		cur, err := q.GetAPIKey(ctx, store.GetAPIKeyParams{BusinessID: businessID, ID: id})
		if err != nil {
			return notFound(err, api.ErrKeyNotFound)
		}
		if cur.RevokedAt != nil {
			return api.ErrAlreadyRevoked
		}
		row, err := q.RevokeAPIKey(ctx, store.RevokeAPIKeyParams{BusinessID: businessID, ID: id, RevokedBy: nullUUID(by.MembershipID)})
		if err != nil {
			return notFound(err, api.ErrAlreadyRevoked)
		}
		out = keyOf(row)
		return audit(ctx, q, businessID, by, api.AuditKeyRevoked, api.TargetKey, id, map[string]any{"name": row.Name, "prefix": row.Prefix})
	})
	return out, err
}

// Authenticate implements api.Authenticator. The business comes from the key row, found by the hash of the
// key through a security definer function (the business is not known yet), never from the request.
func (s *Service) Authenticate(ctx context.Context, key, scope string) (api.Caller, error) {
	ip := api.ClientIPFrom(ctx)
	if wait, blocked := s.misses.blocked(ip); blocked {
		return api.Caller{}, apperr.ErrTooManyRequests.WithRetryAfter(wait).WithDetail("Terlalu banyak kunci yang tidak dikenal dari alamat ini.")
	}
	if !auth.IsAPIKey(key) || len(key) > 200 {
		s.misses.miss(ip)
		return api.Caller{}, api.ErrKeyInvalid
	}
	var found struct {
		id, business uuid.UUID
		scopes       []string
		limit        int32
		revoked      *time.Time
		lastUsed     *time.Time
	}
	hash := auth.HashAPIKey(key)
	err := s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select id, business_id, scopes, rate_limit_per_min, revoked_at, last_used_at from api_key_lookup($1)`, hash).
			Scan(&found.id, &found.business, &found.scopes, &found.limit, &found.revoked, &found.lastUsed)
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			s.misses.miss(ip)
			s.opt.Log.Debug("public api: unknown api key")
			return api.Caller{}, api.ErrKeyInvalid
		}
		return api.Caller{}, fmt.Errorf("api key lookup: %w", err)
	}
	if found.revoked != nil {
		s.rejected(ctx, found.business, found.id, api.RejectedRevoked, scope)
		return api.Caller{}, api.ErrKeyInvalid
	}
	remaining, retry, ok := s.limiter.allow(found.id, int(found.limit))
	if !ok {
		return api.Caller{}, apperr.ErrTooManyRequests.WithRetryAfter(retry).WithDetail("Batas %d permintaan per menit untuk kunci ini terlampaui.", found.limit)
	}
	caller := api.Caller{KeyID: found.id, BusinessID: found.business, Scopes: found.scopes, Limit: int(found.limit), Remaining: remaining}
	if scope != "" && !caller.Has(scope) {
		s.rejected(ctx, found.business, found.id, api.RejectedScope, scope)
		return caller, api.ErrInsufficientScope.WithDetail("Kunci ini butuh scope %s.", scope)
	}
	if found.lastUsed == nil || s.now().Sub(*found.lastUsed) > time.Minute {
		if err := s.tx(ctx, found.business, func(ctx context.Context, q *store.Queries) error {
			return q.TouchAPIKey(ctx, store.TouchAPIKeyParams{BusinessID: found.business, ID: found.id})
		}); err != nil {
			s.opt.Log.Warn("public api: last_used_at not updated", "key_id", found.id, "err", err)
		}
	}
	return caller, nil
}

// rejected writes a rejected use of a known key into the audit log, at most once a minute per key and reason.
func (s *Service) rejected(ctx context.Context, businessID, keyID uuid.UUID, reason, scope string) {
	if !s.audited.allow(keyID.String() + "/" + reason) {
		return
	}
	err := s.tx(ctx, businessID, func(ctx context.Context, q *store.Queries) error {
		return audit(ctx, q, businessID, api.Actor{}, api.AuditKeyRejected, api.TargetKey, keyID, map[string]any{"reason": reason, "scope": scope})
	})
	if err != nil {
		s.opt.Log.Warn("public api: rejected use not audited", "key_id", keyID, "err", err)
	}
}

// keyLimiter counts requests per key in fixed one-minute windows, in memory. Each API instance counts on its
// own (docs/specs/public-api.md "Gotcha").
type keyLimiter struct {
	mu      sync.Mutex
	now     func() time.Time
	windows map[uuid.UUID]*window
}

type window struct {
	start time.Time
	count int
}

func newKeyLimiter(now func() time.Time) *keyLimiter {
	return &keyLimiter{now: now, windows: map[uuid.UUID]*window{}}
}

// allow counts one request. ok is false over the limit, with the whole seconds until the window ends.
func (l *keyLimiter) allow(id uuid.UUID, limit int) (remaining, retryAfter int, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.windows) > 10000 {
		for k, w := range l.windows {
			if now.Sub(w.start) >= time.Minute {
				delete(l.windows, k)
			}
		}
	}
	w := l.windows[id]
	if w == nil || now.Sub(w.start) >= time.Minute {
		w = &window{start: now}
		l.windows[id] = w
	}
	w.count++
	if w.count > limit {
		wait := int((time.Minute - now.Sub(w.start) + time.Second - 1) / time.Second)
		return 0, max(wait, 1), false
	}
	return limit - w.count, 0, true
}

// MaxUnknownKeysPerMinute is how many unknown or malformed keys one address may send in a minute before it is
// refused (429) without a lookup. A valid key never counts.
const MaxUnknownKeysPerMinute = 30

// missLimiter counts unknown keys per caller address in fixed one-minute windows, in memory.
type missLimiter struct {
	mu      sync.Mutex
	now     func() time.Time
	windows map[string]*window
}

func newMissLimiter(now func() time.Time) *missLimiter {
	return &missLimiter{now: now, windows: map[string]*window{}}
}

func (l *missLimiter) blocked(ip string) (retryAfter int, blocked bool) {
	if ip == "" {
		return 0, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.windows[ip]
	now := l.now()
	if w == nil || now.Sub(w.start) >= time.Minute || w.count < MaxUnknownKeysPerMinute {
		return 0, false
	}
	return max(int((time.Minute-now.Sub(w.start)+time.Second-1)/time.Second), 1), true
}

func (l *missLimiter) miss(ip string) {
	if ip == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.windows) > 10000 {
		for k, w := range l.windows {
			if now.Sub(w.start) >= time.Minute {
				delete(l.windows, k)
			}
		}
	}
	w := l.windows[ip]
	if w == nil || now.Sub(w.start) >= time.Minute {
		w = &window{start: now}
		l.windows[ip] = w
	}
	w.count++
}
