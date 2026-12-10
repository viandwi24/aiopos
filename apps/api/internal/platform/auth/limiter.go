package auth

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"time"

	"pos/api/internal/platform/apperr"
)

// Rule is one row of the attempt-limit table (auth-and-roles.md section 7).
type Rule struct {
	Bucket string
	Limit  int           // events allowed inside Window
	Window time.Duration //
	// Backoff makes the lock grow after the limit: each further attempt doubles the wait, starting at
	// BackoffBase and never longer than Window. Without it the lock simply lasts until the oldest
	// event leaves the window.
	Backoff     bool
	BackoffBase time.Duration
}

// Rules are the limits of the table in section 7. Counting what: login and pairing count failures,
// OTP counts requests (a request is the cost, whether or not the account exists).
type Rules struct {
	Login   Rule // 5 failures per 15 minutes per account, then a growing delay
	OTP     Rule // 3 requests per 10 minutes per contact
	Pairing Rule // 5 failures per 10 minutes per IP address
}

// DefaultRules mirror the document.
func DefaultRules() Rules {
	return Rules{
		Login:   Rule{Bucket: "login", Limit: 5, Window: 15 * time.Minute, Backoff: true, BackoffBase: time.Minute},
		OTP:     Rule{Bucket: "otp", Limit: 3, Window: 10 * time.Minute},
		Pairing: Rule{Bucket: "pairing", Limit: 5, Window: 10 * time.Minute},
	}
}

// decide is the whole policy, as a pure function of the event times so it can be tested without a
// database or a clock. events are the attempts recorded for one subject; only those inside the
// window count. It returns how long the caller must wait (0 means go ahead).
func decide(r Rule, events []time.Time, now time.Time) time.Duration {
	inWindow := make([]time.Time, 0, len(events))
	for _, e := range events {
		if now.Sub(e) < r.Window {
			inWindow = append(inWindow, e)
		}
	}
	n := len(inWindow)
	if n < r.Limit {
		return 0
	}
	sort.Slice(inWindow, func(i, j int) bool { return inWindow[i].Before(inWindow[j]) })
	var until time.Time
	if r.Backoff {
		// n == Limit: BackoffBase; n == Limit+1: 2x; ... capped at the window.
		wait := r.BackoffBase
		for i := r.Limit; i < n && wait < r.Window; i++ {
			wait *= 2
		}
		if wait > r.Window {
			wait = r.Window
		}
		until = inWindow[n-1].Add(wait)
	} else {
		// Free again when enough old events have left the window to get under the limit.
		until = inWindow[n-r.Limit].Add(r.Window)
	}
	if d := until.Sub(now); d > 0 {
		return d
	}
	return 0
}

// AttemptStore keeps the events the limiter counts.
type AttemptStore interface {
	Record(ctx context.Context, bucket, subject string, at time.Time) error
	// Since returns the events of the subject not older than since.
	Since(ctx context.Context, bucket, subject string, since time.Time) ([]time.Time, error)
	Clear(ctx context.Context, bucket, subject string) error
}

// Limiter applies Rules on top of an AttemptStore. Check-then-record is not atomic: a burst of
// parallel requests can slip a few extra attempts past the limit before the first one is recorded.
// That is accepted (the lock still engages on the next request) and noted in security.md.
type Limiter struct {
	Store AttemptStore
	Now   func() time.Time
}

func (l *Limiter) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// Check returns a 429 error with Retry-After when the subject is locked out.
func (l *Limiter) Check(ctx context.Context, r Rule, subject string) error {
	now := l.now()
	events, err := l.Store.Since(ctx, r.Bucket, subject, now.Add(-r.Window))
	if err != nil {
		return err
	}
	if wait := decide(r, events, now); wait > 0 {
		secs := int((wait + time.Second - 1) / time.Second)
		return apperr.ErrTooManyRequests.
			WithDetail("Terlalu banyak percobaan. Coba lagi dalam %s.", humanWait(secs)).
			WithRetryAfter(secs)
	}
	return nil
}

// Record counts one event.
func (l *Limiter) Record(ctx context.Context, r Rule, subject string) error {
	return l.Store.Record(ctx, r.Bucket, subject, l.now())
}

// Reset forgets the subject's events (after a successful login).
func (l *Limiter) Reset(ctx context.Context, r Rule, subject string) error {
	return l.Store.Clear(ctx, r.Bucket, subject)
}

func humanWait(secs int) string {
	if secs < 90 {
		return strconv.Itoa(secs) + " detik"
	}
	return strconv.Itoa((secs+59)/60) + " menit"
}

// MemoryAttempts is an AttemptStore in memory, for unit tests and single-process tools.
type MemoryAttempts struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

func (s *MemoryAttempts) key(bucket, subject string) string { return bucket + "\x00" + subject }

// Record implements AttemptStore.
func (s *MemoryAttempts) Record(_ context.Context, bucket, subject string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string][]time.Time{}
	}
	k := s.key(bucket, subject)
	s.m[k] = append(s.m[k], at)
	return nil
}

// Since implements AttemptStore.
func (s *MemoryAttempts) Since(_ context.Context, bucket, subject string, since time.Time) ([]time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []time.Time
	for _, t := range s.m[s.key(bucket, subject)] {
		if !t.Before(since) {
			out = append(out, t)
		}
	}
	return out, nil
}

// Clear implements AttemptStore.
func (s *MemoryAttempts) Clear(_ context.Context, bucket, subject string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, s.key(bucket, subject))
	return nil
}
