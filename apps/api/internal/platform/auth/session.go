package auth

import (
	"context"
	"crypto/hmac"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/tenant"
)

func hmacEqual(a, b []byte) bool { return hmac.Equal(a, b) }

func (s *Service) newSession(ctx context.Context, tx pgx.Tx, userID uuid.UUID, userAgent string) (Session, error) {
	now := s.now()
	token := newSessionToken()
	row := sessionRow{ID: uuid.Must(uuid.NewV7()), UserID: userID, CreatedAt: now, ExpiresAt: now.Add(s.cfg.SessionLifetime)}
	if err := insertSession(ctx, tx, row, hashSessionToken(token), userAgent); err != nil {
		return Session{}, err
	}
	return Session{Token: token, ID: row.ID, UserID: userID, ExpiresAt: row.ExpiresAt}, nil
}

// Login checks the password and opens a session. Failures are counted per account; after the limit
// the answer is 429 with Retry-After, and the wait doubles with each further attempt.
func (s *Service) Login(ctx context.Context, login, password, userAgent string) (Session, error) {
	c, err := ParseLogin(login)
	if err != nil || len(password) > MaxPasswordBytes {
		// Counted nowhere: there is no account to protect, and the answer is the same as for a bad password.
		return Session{}, ErrInvalidCredentials
	}
	rule := s.cfg.Rules.Login
	subject := subjectKey(s.cfg.Secret, c.Value)
	if err := s.limiter.Check(ctx, rule, subject); err != nil {
		return Session{}, err
	}

	var (
		u     User
		found bool
	)
	if err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		u, found, err = userByContact(ctx, tx, c)
		return err
	}); err != nil {
		return Session{}, err
	}
	hash := s.dummyHash
	if found {
		hash = u.PasswordHash
	}
	ok, stored, verr := s.verify(ctx, hash, password)
	if verr != nil {
		return Session{}, verr
	}
	if !found || !ok {
		if err := s.limiter.Record(ctx, rule, subject); err != nil {
			return Session{}, err
		}
		return Session{}, ErrInvalidCredentials
	}
	// The password was right, so these answers disclose nothing to a stranger.
	if u.Disabled {
		return Session{}, ErrDisabled
	}
	if !u.Verified() {
		return Session{}, ErrNotVerified
	}

	var sess Session
	err = s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if NeedsRehash(stored, s.cfg.Argon) {
			if h, err := s.hash(ctx, password); err == nil {
				if err := setPasswordHash(ctx, tx, u.ID, h); err != nil {
					return err
				}
			}
		}
		var err error
		sess, err = s.newSession(ctx, tx, u.ID, userAgent)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	return sess, s.limiter.Reset(ctx, rule, subject)
}

// SessionInfo is a valid session, as the middleware needs it.
type SessionInfo struct {
	ID       uuid.UUID
	UserID   uuid.UUID
	ReauthAt time.Time
}

// NeedsReauth reports whether the password was last entered longer ago than the window.
func (i SessionInfo) NeedsReauth(now time.Time, window time.Duration) bool {
	return now.Sub(i.ReauthAt) > window
}

// sessionUsable is the session lifetime rule: not revoked, inside the absolute limit, not idle too
// long, account still enabled.
func sessionUsable(r sessionRow, now time.Time, idle time.Duration) bool {
	return !r.Revoked && !r.Disabled && now.Before(r.ExpiresAt) && now.Sub(r.LastSeenAt) <= idle
}

// Authenticate resolves a session cookie. Every failure is the same 401: the client learns nothing
// about why (expired, revoked, never existed).
func (s *Service) Authenticate(ctx context.Context, token string) (SessionInfo, error) {
	if token == "" || len(token) > 200 {
		return SessionInfo{}, ErrSessionInvalid
	}
	var (
		row   sessionRow
		found bool
	)
	now := s.now()
	err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		row, found, err = sessionByHash(ctx, tx, hashSessionToken(token))
		if err != nil || !found || !sessionUsable(row, now, s.cfg.IdleTimeout) {
			return err
		}
		// One write per TouchEvery per session, not one per request.
		if now.Sub(row.LastSeenAt) >= s.cfg.TouchEvery {
			return touchSession(ctx, tx, row.ID, now)
		}
		return nil
	})
	if err != nil {
		return SessionInfo{}, err
	}
	if !found || !sessionUsable(row, now, s.cfg.IdleTimeout) {
		return SessionInfo{}, ErrSessionInvalid
	}
	return SessionInfo{ID: row.ID, UserID: row.UserID, ReauthAt: row.ReauthAt}, nil
}

// Logout revokes one session.
func (s *Service) Logout(ctx context.Context, sessionID uuid.UUID) error {
	return s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return revokeSession(ctx, tx, sessionID, s.now())
	})
}

// Reauth takes the password again for a sensitive action. A wrong password counts like a failed
// login of the same account.
func (s *Service) Reauth(ctx context.Context, sess SessionInfo, password string) error {
	var (
		u     User
		found bool
	)
	if err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		u, found, err = userByID(ctx, tx, sess.UserID)
		return err
	}); err != nil {
		return err
	}
	if !found || u.Disabled {
		return ErrSessionInvalid
	}
	// A counter of its own, keyed by the account id (login counts per contact the user typed), so
	// failed re-entries here do not lock the account out of login.
	rule := s.cfg.Rules.Login
	subject := subjectKey(s.cfg.Secret, u.ID.String())
	if err := s.limiter.Check(ctx, rule, subject); err != nil {
		return err
	}
	ok := false
	if len(password) <= MaxPasswordBytes {
		var err error
		if ok, _, err = s.verify(ctx, u.PasswordHash, password); err != nil {
			return err
		}
	}
	if !ok {
		if err := s.limiter.Record(ctx, rule, subject); err != nil {
			return err
		}
		return ErrInvalidCredentials
	}
	if err := s.limiter.Reset(ctx, rule, subject); err != nil {
		return err
	}
	return s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return setReauth(ctx, tx, sess.ID, s.now())
	})
}

// RequireReauth returns ErrReauthRequired when the session's password entry is too old.
func (s *Service) RequireReauth(sess SessionInfo) error {
	if sess.NeedsReauth(s.now(), s.cfg.ReauthWindow) {
		return ErrReauthRequired
	}
	return nil
}

// User returns the account of a session, for GET /auth/session.
func (s *Service) User(ctx context.Context, id uuid.UUID) (User, error) {
	var (
		u     User
		found bool
	)
	err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		u, found, err = userByID(ctx, tx, id)
		return err
	})
	if err == nil && !found {
		err = ErrSessionInvalid
	}
	return u, err
}

// Memberships lists where the account works, through the member_self_lookup policy.
func (s *Service) Memberships(ctx context.Context, userID uuid.UUID) ([]Membership, error) {
	var out []Membership
	err := s.runner.LookupTx(ctx, tenant.Lookup{UserID: userID}, func(ctx context.Context, tx pgx.Tx) (err error) {
		out, err = membershipsOf(ctx, tx, userID)
		return err
	})
	return out, err
}

// Member resolves the membership of the account in the business named by X-Business-Id. The
// business is trusted only after this check, never because the header said so.
func (s *Service) Member(ctx context.Context, userID, businessID uuid.UUID) (Membership, error) {
	var (
		m     Membership
		found bool
	)
	err := s.runner.LookupTx(ctx, tenant.Lookup{UserID: userID}, func(ctx context.Context, tx pgx.Tx) (err error) {
		m, found, err = membershipIn(ctx, tx, userID, businessID)
		return err
	})
	if err != nil {
		return Membership{}, err
	}
	if !found {
		return Membership{}, ErrNotMember
	}
	if !m.Scope.All() {
		// The lookup policy shows the membership row only; the list of outlets is read as the
		// business, now that the membership proves the account belongs to it.
		err := s.runner.ReadTx(ctx, m.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
			ids, err := membershipOutlets(ctx, tx, m.BusinessID, m.ID)
			m.Scope = ScopeOf(ids)
			return err
		})
		if err != nil {
			return Membership{}, err
		}
	}
	return m, nil
}

// AuthenticateDevice resolves "Authorization: Bearer pdv_..." to the paired device. A revoked
// device is refused with ErrDeviceRevoked, unless allowRevoked is set: then it is returned with
// Revoked true, for the one operation that still takes its data (push, held for review).
func (s *Service) AuthenticateDevice(ctx context.Context, token string, allowRevoked bool) (DeviceRecord, error) {
	if !IsDeviceToken(token) || len(token) > 100 {
		return DeviceRecord{}, ErrDeviceTokenInvalid
	}
	hash := HashDeviceToken(token)
	var (
		d     DeviceRecord
		found bool
	)
	err := s.runner.LookupTx(ctx, tenant.Lookup{DeviceTokenHash: hash}, func(ctx context.Context, tx pgx.Tx) (err error) {
		d, found, err = deviceByTokenHash(ctx, tx, hash)
		return err
	})
	if err != nil {
		return DeviceRecord{}, err
	}
	if !found {
		return DeviceRecord{}, ErrDeviceTokenInvalid
	}
	if d.Revoked {
		if !allowRevoked {
			return DeviceRecord{}, ErrDeviceRevoked
		}
		return d, nil // not seen as alive: no heartbeat
	}
	// Best effort heartbeat, at most once a minute per device; a failure must not refuse a sale.
	_ = s.runner.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update devices set last_seen_at = $2::timestamptz where id = $1
			and (last_seen_at is null or last_seen_at < $2::timestamptz - interval '1 minute')`, d.ID, s.now())
		return err
	})
	return d, nil
}
