package auth

import (
	"context"
	"runtime"
	"time"

	"pos/api/internal/platform/apperr"
)

// ErrBusy answers when too many password hashes are already running. argon2id is deliberately
// memory hungry (19 MiB per call), and Register, Login and ResetPassword are reachable without
// credentials, so unbounded parallelism would let one client exhaust the server's memory.
var ErrBusy = apperr.New(apperr.KindUnavailable, "server_busy", "Server sedang sibuk, coba lagi sebentar").WithRetryAfter(2)

// argonGate limits how many argon2 computations run at once. Waiting callers hold no argon
// memory, and give up after wait or when their context ends.
type argonGate struct {
	slots chan struct{}
	wait  time.Duration
}

func newArgonGate(slots int, wait time.Duration) *argonGate {
	if slots <= 0 {
		slots = runtime.GOMAXPROCS(0)
	}
	if wait <= 0 {
		wait = 2 * time.Second
	}
	return &argonGate{slots: make(chan struct{}, slots), wait: wait}
}

// do runs fn in a slot. It returns ErrBusy when no slot frees up in time, or the context's error.
func (g *argonGate) do(ctx context.Context, fn func()) error {
	select {
	case g.slots <- struct{}{}:
	default:
		t := time.NewTimer(g.wait)
		defer t.Stop()
		select {
		case g.slots <- struct{}{}:
		case <-t.C:
			return ErrBusy
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer func() { <-g.slots }()
	fn()
	return nil
}

// hash is HashPassword inside the gate.
func (s *Service) hash(ctx context.Context, password string) (out string, err error) {
	if gerr := s.argon.do(ctx, func() { out, err = HashPassword(s.cfg.Argon, password) }); gerr != nil {
		return "", gerr
	}
	return out, err
}

// verify is VerifyPassword inside the gate.
func (s *Service) verify(ctx context.Context, encoded, password string) (ok bool, params ArgonParams, err error) {
	if gerr := s.argon.do(ctx, func() { ok, params, err = VerifyPassword(encoded, password) }); gerr != nil {
		return false, params, gerr
	}
	return ok, params, err
}

// validCodeShape reports whether code looks like a one-time code (six digits). Checked before any
// expensive work, so a request that cannot be right costs nothing.
func validCodeShape(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
