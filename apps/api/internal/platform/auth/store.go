package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pos/api/internal/platform/tenant"
)

// SQL for auth. It is written by hand (not sqlc) because it runs in GlobalTx and LookupTx before a
// business exists, and every statement is short enough to read here. Tables touched: users,
// sessions, otp_challenges, auth_attempts (no RLS) and, through the lookup policies, devices,
// memberships and businesses (read only).

// User is the account row auth needs.
type User struct {
	ID            uuid.UUID
	Email, Phone  *string
	EmailVerified bool
	PhoneVerified bool
	PasswordHash  string
	FullName      string
	Disabled      bool
}

// Verified reports whether at least one contact was proven with a code.
func (u User) Verified() bool { return u.EmailVerified || u.PhoneVerified }

const userCols = `id, email::text, phone, email_verified_at is not null, phone_verified_at is not null,
	password_hash, full_name, disabled_at is not null`

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.Phone, &u.EmailVerified, &u.PhoneVerified, &u.PasswordHash, &u.FullName, &u.Disabled)
	return u, err
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func insertUser(ctx context.Context, tx pgx.Tx, u User) error {
	_, err := tx.Exec(ctx, `insert into users (id, email, phone, password_hash, full_name) values ($1, $2, $3, $4, $5)`,
		u.ID, u.Email, u.Phone, u.PasswordHash, u.FullName)
	return err
}

func userByContact(ctx context.Context, tx pgx.Tx, c Contact) (User, bool, error) {
	col := "phone"
	if c.Kind == ContactEmail {
		col = "email"
	}
	u, err := scanUser(tx.QueryRow(ctx, `select `+userCols+` from users where `+col+` = $1`, c.Value))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, nil
	}
	return u, err == nil, err
}

func userByID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (User, bool, error) {
	u, err := scanUser(tx.QueryRow(ctx, `select `+userCols+` from users where id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, nil
	}
	return u, err == nil, err
}

func markVerified(ctx context.Context, tx pgx.Tx, id uuid.UUID, kind ContactKind, at time.Time) error {
	col := "phone_verified_at"
	if kind == ContactEmail {
		col = "email_verified_at"
	}
	_, err := tx.Exec(ctx, `update users set `+col+` = coalesce(`+col+`, $2) where id = $1`, id, at)
	return err
}

func setPasswordHash(ctx context.Context, tx pgx.Tx, id uuid.UUID, hash string) error {
	_, err := tx.Exec(ctx, `update users set password_hash = $2 where id = $1`, id, hash)
	return err
}

// ---- sessions ----

type sessionRow struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	ReauthAt   time.Time
	Revoked    bool
	Disabled   bool // the account was disabled after the session started
}

func insertSession(ctx context.Context, tx pgx.Tx, s sessionRow, tokenHash []byte, userAgent string) error {
	_, err := tx.Exec(ctx, `insert into sessions (id, user_id, token_hash, created_at, last_seen_at, expires_at, reauth_at, user_agent)
		values ($1, $2, $3, $4, $4, $5, $4, nullif($6, ''))`,
		s.ID, s.UserID, tokenHash, s.CreatedAt, s.ExpiresAt, truncate(userAgent, 300))
	return err
}

func sessionByHash(ctx context.Context, tx pgx.Tx, tokenHash []byte) (sessionRow, bool, error) {
	var s sessionRow
	err := tx.QueryRow(ctx, `select s.id, s.user_id, s.created_at, s.last_seen_at, s.expires_at, s.reauth_at,
			s.revoked_at is not null, u.disabled_at is not null
		from sessions s join users u on u.id = s.user_id where s.token_hash = $1`, tokenHash).
		Scan(&s.ID, &s.UserID, &s.CreatedAt, &s.LastSeenAt, &s.ExpiresAt, &s.ReauthAt, &s.Revoked, &s.Disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return sessionRow{}, false, nil
	}
	return s, err == nil, err
}

func touchSession(ctx context.Context, tx pgx.Tx, id uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `update sessions set last_seen_at = $2 where id = $1`, id, at)
	return err
}

func setReauth(ctx context.Context, tx pgx.Tx, id uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `update sessions set reauth_at = $2 where id = $1 and revoked_at is null`, id, at)
	return err
}

func revokeSession(ctx context.Context, tx pgx.Tx, id uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `update sessions set revoked_at = $2 where id = $1 and revoked_at is null`, id, at)
	return err
}

func revokeUserSessions(ctx context.Context, tx pgx.Tx, userID uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `update sessions set revoked_at = $2 where user_id = $1 and revoked_at is null`, userID, at)
	return err
}

// revokeOtherSessions ends every session of the account except the one asked from; it returns how many.
func revokeOtherSessions(ctx context.Context, tx pgx.Tx, userID, keep uuid.UUID, at time.Time) (int, error) {
	tag, err := tx.Exec(ctx, `update sessions set revoked_at = $3 where user_id = $1 and id <> $2 and revoked_at is null`, userID, keep, at)
	return int(tag.RowsAffected()), err
}

func setFullName(ctx context.Context, tx pgx.Tx, id uuid.UUID, name string) error {
	_, err := tx.Exec(ctx, `update users set full_name = $2 where id = $1`, id, name)
	return err
}

// setContact replaces the phone or email of the account with a value that was just proven. Another
// account holding it is a unique violation, which the caller turns into ErrContactTaken.
func setContact(ctx context.Context, tx pgx.Tx, id uuid.UUID, c Contact, at time.Time) error {
	col, verified := "phone", "phone_verified_at"
	if c.Kind == ContactEmail {
		col, verified = "email", "email_verified_at"
	}
	_, err := tx.Exec(ctx, `update users set `+col+` = $2, `+verified+` = $3 where id = $1`, id, c.Value, at)
	return err
}

// ---- one-time codes ----

type challengeRow struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	CodeHash  []byte
	ExpiresAt time.Time
	Attempts  int
}

// closeChallenges burns every open code of the contact and purpose: a new request replaces the old.
func closeChallenges(ctx context.Context, tx pgx.Tx, c Contact, p Purpose, at time.Time) error {
	_, err := tx.Exec(ctx, `update otp_challenges set consumed_at = $3
		where contact = $1 and purpose = $2 and consumed_at is null`, c.Value, string(p), at)
	return err
}

func insertChallenge(ctx context.Context, tx pgx.Tx, id, userID uuid.UUID, c Contact, p Purpose, hash []byte, at, expires time.Time) error {
	_, err := tx.Exec(ctx, `insert into otp_challenges (id, purpose, contact_kind, contact, user_id, code_hash, created_at, expires_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8)`, id, string(p), string(c.Kind), c.Value, userID, hash, at, expires)
	return err
}

// openChallenge locks the newest unused code, so two parallel guesses cannot both read attempts=0.
func openChallenge(ctx context.Context, tx pgx.Tx, c Contact, p Purpose) (challengeRow, bool, error) {
	var ch challengeRow
	err := tx.QueryRow(ctx, `select id, user_id, code_hash, expires_at, attempts from otp_challenges
		where contact = $1 and purpose = $2 and consumed_at is null
		order by created_at desc limit 1 for update`, c.Value, string(p)).
		Scan(&ch.ID, &ch.UserID, &ch.CodeHash, &ch.ExpiresAt, &ch.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return challengeRow{}, false, nil
	}
	return ch, err == nil, err
}

func bumpChallenge(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `update otp_challenges set attempts = attempts + 1 where id = $1`, id)
	return err
}

func consumeChallenge(ctx context.Context, tx pgx.Tx, id uuid.UUID, at time.Time) error {
	_, err := tx.Exec(ctx, `update otp_challenges set consumed_at = $2 where id = $1`, id, at)
	return err
}

// ---- memberships and devices (lookup policies) ----

// Membership is one place an account works.
type Membership struct {
	ID           uuid.UUID
	BusinessID   uuid.UUID
	BusinessName string
	Role         Role
	Perms        PermissionSet
	// AllOutlets: the member works in every outlet (an owner always does). Else the outlets are in
	// membership_outlets, read by Service.Member into Scope.
	AllOutlets bool
	Scope      OutletScope
}

const membershipSQL = `select m.id, m.business_id, b.name, m.role, m.permissions_add, m.permissions_remove, m.all_outlets
	from memberships m join businesses b on b.id = m.business_id
	where m.user_id = $1 and m.status = 'active' and b.deleted_at is null`

func scanMembership(row pgx.Row) (Membership, error) {
	var (
		m           Membership
		role        string
		add, remove []string
	)
	if err := row.Scan(&m.ID, &m.BusinessID, &m.BusinessName, &role, &add, &remove, &m.AllOutlets); err != nil {
		return Membership{}, err
	}
	m.Role = Role(role)
	m.Perms = Effective(m.Role, add, remove)
	if m.AllOutlets || m.Role == RoleOwner {
		m.Scope = ScopeAll()
	}
	return m, nil
}

func membershipsOf(ctx context.Context, tx pgx.Tx, userID uuid.UUID) ([]Membership, error) {
	rows, err := tx.Query(ctx, membershipSQL+` order by b.created_at, m.created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Membership
	for rows.Next() {
		m, err := scanMembership(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func membershipIn(ctx context.Context, tx pgx.Tx, userID, businessID uuid.UUID) (Membership, bool, error) {
	m, err := scanMembership(tx.QueryRow(ctx, membershipSQL+` and m.business_id = $2`, userID, businessID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Membership{}, false, nil
	}
	return m, err == nil, err
}

// membershipOutlets lists the outlets a member limited to some outlets works in.
func membershipOutlets(ctx context.Context, tx pgx.Tx, businessID, membershipID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `select outlet_id from membership_outlets where business_id = $1 and membership_id = $2`,
		businessID, membershipID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// DeviceRecord is a paired device found by its token.
type DeviceRecord struct {
	ID         uuid.UUID
	BusinessID uuid.UUID
	OutletID   uuid.UUID
	Role       string
	// Revoked: the owner cut the device off. Only push still accepts it (data held for review).
	Revoked bool
}

func deviceByTokenHash(ctx context.Context, tx pgx.Tx, hash string) (DeviceRecord, bool, error) {
	var d DeviceRecord
	err := tx.QueryRow(ctx, `select id, business_id, outlet_id, role, revoked_at is not null from devices
		where token_hash = $1`, hash).Scan(&d.ID, &d.BusinessID, &d.OutletID, &d.Role, &d.Revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return DeviceRecord{}, false, nil
	}
	return d, err == nil, err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// ---- attempt counters ----

// PGAttempts keeps limiter events in auth_attempts.
type PGAttempts struct{ Runner *tenant.Runner }

// Record implements AttemptStore. Old events of the same subject are dropped on the way, so the
// table stays small without a cleanup job.
func (p PGAttempts) Record(ctx context.Context, bucket, subject string, at time.Time) error {
	return p.Runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from auth_attempts where bucket = $1 and subject = $2 and at < $3`,
			bucket, subject, at.Add(-24*time.Hour)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into auth_attempts (bucket, subject, at) values ($1, $2, $3)`, bucket, subject, at)
		return err
	})
}

// Since implements AttemptStore.
func (p PGAttempts) Since(ctx context.Context, bucket, subject string, since time.Time) ([]time.Time, error) {
	var out []time.Time
	err := p.Runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select at from auth_attempts where bucket = $1 and subject = $2 and at >= $3 order by at`,
			bucket, subject, since)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t time.Time
			if err := rows.Scan(&t); err != nil {
				return err
			}
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}

// Clear implements AttemptStore.
func (p PGAttempts) Clear(ctx context.Context, bucket, subject string) error {
	return p.Runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `delete from auth_attempts where bucket = $1 and subject = $2`, bucket, subject)
		return err
	})
}
