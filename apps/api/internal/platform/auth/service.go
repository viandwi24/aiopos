// Package auth is accounts, sessions, device tokens, roles and permissions
// (docs/architecture/auth-and-roles.md, security.md, ADR-0011).
//
// It sits in platform because every domain needs it and it knows no business rule: it answers "who
// is calling and what may they do", and the HTTP layer turns that into a Principal in the request
// context. Passwords are argon2id, session and device tokens are random and stored only as hashes,
// one-time codes go through the OTPSender interface (a mock in this phase: no real SMS provider).
package auth

import (
	"errors"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Errors with stable codes (docs/architecture/api-conventions.md section 3).
var (
	ErrInvalidCredentials = apperr.New(apperr.KindUnauthenticated, "invalid_credentials", "Nomor, email, atau password salah")
	ErrSessionInvalid     = apperr.New(apperr.KindUnauthenticated, "session_invalid", "Sesi tidak berlaku, silakan masuk lagi")
	// ErrDeviceRevoked is the fixed answer to every request of a revoked device except push.
	ErrDeviceRevoked      = apperr.New(apperr.KindUnauthenticated, "device_revoked", "Perangkat ini sudah dicabut. Pasang ulang untuk memakainya lagi")
	ErrDeviceTokenInvalid = apperr.New(apperr.KindUnauthenticated, "device_token_invalid", "Perangkat tidak dikenal atau sudah dicabut")
	ErrNotVerified        = apperr.New(apperr.KindForbidden, "account_not_verified", "Akun belum diverifikasi")
	ErrDisabled           = apperr.New(apperr.KindForbidden, "account_disabled", "Akun dinonaktifkan")
	ErrReauthRequired     = apperr.New(apperr.KindForbidden, "reauth_required", "Masukkan password lagi untuk melanjutkan")
	ErrNotMember          = apperr.New(apperr.KindForbidden, "not_a_member", "Kamu bukan anggota usaha ini")
	ErrOTPInvalid         = apperr.New(apperr.KindUnprocessable, "otp_invalid", "Kode salah atau sudah kedaluwarsa")
	ErrAccountExists      = apperr.New(apperr.KindConflict, "account_exists", "Nomor atau email sudah terdaftar")
	ErrOTPDelivery        = apperr.New(apperr.KindUnavailable, "otp_delivery_failed", "Kode tidak bisa dikirim sekarang")
)

// Config tunes the service. The zero value of every duration means "the documented default".
type Config struct {
	// Secret keys the HMACs (one-time codes, CSRF, counters). Same value as SESSION_SECRET.
	Secret []byte
	Argon  ArgonParams
	Rules  Rules

	SessionLifetime time.Duration // absolute limit, 30 days
	IdleTimeout     time.Duration // 7 days without a request
	ReauthWindow    time.Duration // 15 minutes
	TouchEvery      time.Duration // last_seen_at write throttle
	OTPTTL          time.Duration // 10 minutes
	PairingTTL      time.Duration // 10 minutes, how long a device pairing code works
	OTPMaxAttempts  int           // wrong guesses before a code is burnt

	// FixedOTP makes every one-time code this value (staging). Empty: random six digits.
	FixedOTP string

	// ArgonSlots is how many password hashes may run at once (default GOMAXPROCS); ArgonWait is how
	// long a request waits for a slot before it gets 503 server_busy (default 2 s).
	ArgonSlots int
	ArgonWait  time.Duration

	// Now is the clock; tests move it.
	Now func() time.Time
}

func (c Config) withDefaults() Config {
	if c.Argon == (ArgonParams{}) {
		c.Argon = DefaultArgon
	}
	if c.Rules == (Rules{}) {
		c.Rules = DefaultRules()
	}
	def := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	def(&c.SessionLifetime, 30*24*time.Hour)
	def(&c.IdleTimeout, 7*24*time.Hour)
	def(&c.ReauthWindow, 15*time.Minute)
	def(&c.TouchEvery, time.Minute)
	def(&c.OTPTTL, 10*time.Minute)
	def(&c.PairingTTL, 10*time.Minute)
	if c.OTPMaxAttempts == 0 {
		c.OTPMaxAttempts = 5
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return c
}

// Service is the auth use cases. Safe for concurrent use.
type Service struct {
	runner  *tenant.Runner
	sender  OTPSender
	limiter *Limiter
	cfg     Config
	// dummyHash is verified when the account does not exist, so "no such account" and "wrong
	// password" cost the same time.
	dummyHash string
	argon     *argonGate
}

// MinSecretBytes is the shortest accepted Config.Secret.
const MinSecretBytes = 32

// New builds the service. attempts may be nil: counters then live in the database (PGAttempts).
func New(runner *tenant.Runner, sender OTPSender, attempts AttemptStore, cfg Config) (*Service, error) {
	if len(cfg.Secret) < MinSecretBytes {
		return nil, errors.New("auth: secret must be at least 32 bytes")
	}
	if runner == nil || sender == nil {
		return nil, errors.New("auth: runner and sender are required")
	}
	cfg = cfg.withDefaults()
	if attempts == nil {
		attempts = PGAttempts{Runner: runner}
	}
	dummy, err := HashPassword(cfg.Argon, "dummy-password-for-timing")
	if err != nil {
		return nil, err
	}
	return &Service{runner: runner, sender: sender, limiter: &Limiter{Store: attempts, Now: cfg.Now}, cfg: cfg, dummyHash: dummy,
		argon: newArgonGate(cfg.ArgonSlots, cfg.ArgonWait)}, nil
}

func (s *Service) now() time.Time { return s.cfg.Now() }

// CSRF is the anti-CSRF token for a session.
func (s *Service) CSRF(sessionID uuid.UUID) string { return CSRFToken(s.cfg.Secret, sessionID) }

// ValidCSRF checks the header value of a request.
func (s *Service) ValidCSRF(sessionID uuid.UUID, got string) bool {
	return got != "" && ValidCSRF(s.cfg.Secret, sessionID, got)
}

// SessionLifetime is the cookie's Max-Age.
func (s *Service) SessionLifetime() time.Duration { return s.cfg.SessionLifetime }
