package httpx

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// IdempotencyTTL is how long a result is kept per key (api-conventions.md section 4).
const IdempotencyTTL = 24 * time.Hour

// IdempotencyStaleAfter is how long an unfinished request holds its key before a retry may take
// over; it covers a server that died mid-request.
const IdempotencyStaleAfter = 60 * time.Second

// Outcome is what Begin found for a key.
type Outcome int

const (
	// OutcomeNew: the caller owns the key and must run the request, then Complete or Release.
	OutcomeNew Outcome = iota
	// OutcomeReplay: a finished result exists; Stored holds it.
	OutcomeReplay
	// OutcomeInProgress: another request with this key is still running.
	OutcomeInProgress
	// OutcomeMismatch: the key was used with a different request.
	OutcomeMismatch
)

// StoredResponse is a finished response kept for replay.
type StoredResponse struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

// IdempotencyStore keeps results per (scope, key). Scope is the caller identity, so two callers
// can never read each other's results. Implementations: MemoryIdempotencyStore (tests, dev) and
// db.IdempotencyStore (Postgres).
type IdempotencyStore interface {
	Begin(ctx context.Context, scope, key string, fingerprint []byte) (Outcome, *StoredResponse, error)
	Complete(ctx context.Context, scope, key string, resp StoredResponse) error
	// Release frees a key without a result so the client may retry (server error, panic).
	Release(ctx context.Context, scope, key string) error
}

// IdempotencyOptions configures the middleware.
type IdempotencyOptions struct {
	Store IdempotencyStore
	// Scope identifies the caller. Default: a hash of the Authorization header, the session
	// cookie and X-Business-Id. Auth (issue #9) replaces it with the verified principal.
	Scope func(*http.Request) string
	// FingerprintKey, when set, makes the stored request fingerprint an HMAC-SHA256 under this key
	// instead of a plain hash. The fingerprint is kept for 24 hours; for bodies that carry a secret
	// (auth/reset has new_password) a plain hash of a guessable value could be tested offline from
	// a copy of the table. Production sets it (SESSION_SECRET); tests may leave it empty.
	FingerprintKey []byte
}

// replayedHeaders are the response headers worth replaying.
var replayedHeaders = []string{"Content-Type", "Location", "ETag", "Retry-After"}

// Idempotency makes POST requests that carry an Idempotency-Key safe to repeat: the first one
// runs, later ones with the same key and request return the stored response. The same key with a
// different request is 422 idempotency_key_reused; while the first is still running, 409
// idempotency_in_progress. A POST without the header passes through (operations that require it
// say so in the OpenAPI contract and the generated wrapper rejects them).
func Idempotency(opt IdempotencyOptions) Middleware {
	scopeOf := opt.Scope
	if scopeOf == nil {
		scopeOf = defaultScope
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := r.Header.Get("Idempotency-Key")
			if r.Method != http.MethodPost || raw == "" {
				next.ServeHTTP(w, r)
				return
			}
			key, err := uuid.Parse(raw)
			if err != nil {
				WriteProblem(w, r, apperr.ErrBadRequest.
					WithDetail("Idempotency-Key harus berupa UUID.").
					WithField("Idempotency-Key", "format", "Harus UUID"))
				return
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				WriteProblem(w, r, err)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))

			scope, k := scopeOf(r), key.String()
			outcome, stored, err := opt.Store.Begin(r.Context(), scope, k, fingerprint(opt.FingerprintKey, r, body))
			if err != nil {
				WriteProblem(w, r, apperr.ErrInternal.Wrap(err))
				return
			}
			switch outcome {
			case OutcomeReplay:
				replay(w, stored)
				return
			case OutcomeInProgress:
				WriteProblem(w, r, apperr.ErrIdempotencyBusy.WithRetryAfter(1))
				return
			case OutcomeMismatch:
				WriteProblem(w, r, apperr.ErrIdempotencyReused)
				return
			}

			rec := &recorder{ResponseWriter: w, status: http.StatusOK, buf: &bytes.Buffer{}}
			finished := false
			defer func() {
				if finished {
					return
				}
				// Panic or abort: free the key. Fresh context, the request's may be cancelled.
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = opt.Store.Release(ctx, scope, k)
			}()
			next.ServeHTTP(rec, r)
			finished = true

			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
			defer cancel()
			// A response marked no-store carries something that must not be kept, such as a device
			// token shown once. It is not stored, so a retry with the same key runs again.
			if !cacheable(rec.status) || strings.Contains(strings.ToLower(rec.Header().Get("Cache-Control")), "no-store") {
				if err := opt.Store.Release(ctx, scope, k); err != nil {
					LoggerFrom(r.Context()).Error("idempotency release", "err", err)
				}
				return
			}
			resp := StoredResponse{Status: rec.status, Headers: map[string]string{}, Body: rec.buf.Bytes()}
			for _, h := range replayedHeaders {
				if v := rec.Header().Get(h); v != "" {
					resp.Headers[h] = v
				}
			}
			if err := opt.Store.Complete(ctx, scope, k, resp); err != nil {
				LoggerFrom(r.Context()).Error("idempotency complete", "err", err)
			}
		})
	}
}

// cacheable: keep results that will not change on retry. Server errors, rate limits and
// authentication failures are transient, so the client must be able to retry with the same key.
func cacheable(status int) bool {
	switch {
	case status >= 500:
		return false
	case status == http.StatusUnauthorized, status == http.StatusForbidden, status == http.StatusTooManyRequests:
		return false
	}
	return true
}

func replay(w http.ResponseWriter, s *StoredResponse) {
	for k, v := range s.Headers {
		w.Header().Set(k, v)
	}
	w.Header().Set("Idempotent-Replayed", "true")
	w.WriteHeader(s.Status)
	_, _ = w.Write(s.Body)
}

func fingerprint(key []byte, r *http.Request, body []byte) []byte {
	h := sha256.New()
	if len(key) > 0 {
		h = hmac.New(sha256.New, key)
	}
	h.Write([]byte(r.Method))
	h.Write([]byte{0})
	h.Write([]byte(r.URL.EscapedPath()))
	h.Write([]byte{0})
	h.Write([]byte(r.URL.RawQuery))
	h.Write([]byte{0})
	h.Write(body)
	return h.Sum(nil)
}

func defaultScope(r *http.Request) string {
	h := sha256.New()
	h.Write([]byte(r.Header.Get("Authorization")))
	h.Write([]byte{0})
	if c, err := r.Cookie("session"); err == nil {
		h.Write([]byte(c.Value))
	}
	h.Write([]byte{0})
	h.Write([]byte(r.Header.Get("X-Business-Id")))
	return hex.EncodeToString(h.Sum(nil))
}

// recorder passes the response through and keeps a copy for storage.
type recorder struct {
	http.ResponseWriter
	status int
	buf    *bytes.Buffer
}

func (r *recorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	r.buf.Write(b)
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
