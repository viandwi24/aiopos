package auth

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/apperr"
)

// Signed-in account changes (PAR-19): password, name, phone and email, and ending the other sessions.
// A password or code never reaches a log or an audit entry; the audit entries written by the HTTP layer
// hold only the action and, for a contact, its kind.

var (
	ErrContactTaken = apperr.New(apperr.KindUnprocessable, "contact_taken", "Nomor atau email itu sudah dipakai akun lain").
			WithField("value", "taken", "Sudah dipakai akun lain.")
	ErrContactSame = apperr.New(apperr.KindUnprocessable, "contact_same", "Itu sudah nomor atau email akunmu").
			WithField("value", "same", "Sama dengan yang sekarang.")
)

// Profile is the account as the profile page shows it.
type Profile struct {
	ID            uuid.UUID
	FullName      string
	Phone, Email  *string
	PhoneVerified bool
	EmailVerified bool
}

// Profile returns the account behind a session.
func (s *Service) Profile(ctx context.Context, id uuid.UUID) (Profile, error) {
	u, err := s.User(ctx, id)
	if err != nil {
		return Profile{}, err
	}
	return profileOf(u), nil
}

func profileOf(u User) Profile {
	return Profile{ID: u.ID, FullName: u.FullName, Phone: u.Phone, Email: u.Email, PhoneVerified: u.PhoneVerified, EmailVerified: u.EmailVerified}
}

// UpdateName changes the display name of the account.
func (s *Service) UpdateName(ctx context.Context, id uuid.UUID, name string) (Profile, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 2 || n > 120 {
		return Profile{}, apperr.ErrValidation.WithField("full_name", "invalid", "Nama 2 sampai 120 karakter.")
	}
	if err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error { return setFullName(ctx, tx, id, name) }); err != nil {
		return Profile{}, err
	}
	return s.Profile(ctx, id)
}

// ChangePassword sets a new password for a signed-in account. The current password is required and a
// wrong one counts in the same limit as a failed login (a stolen session cannot guess it forever). Every
// other session of the account ends; the current one stays and counts as a fresh password entry.
func (s *Service) ChangePassword(ctx context.Context, sess SessionInfo, current, next string) (revoked int, err error) {
	if e := validatePassword(next); e != nil {
		return 0, apperr.ErrValidation.WithField("new_password", e.Fields()[0].Code, e.Fields()[0].Message)
	}
	if next == current {
		return 0, apperr.ErrValidation.WithField("new_password", "same_as_current", "Password baru harus berbeda dari yang lama.")
	}
	var u User
	var found bool
	if err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		u, found, err = userByID(ctx, tx, sess.UserID)
		return err
	}); err != nil {
		return 0, err
	}
	if !found || u.Disabled {
		return 0, ErrSessionInvalid
	}
	rule := s.cfg.Rules.Login
	subject := subjectKey(s.cfg.Secret, u.ID.String())
	if err := s.limiter.Check(ctx, rule, subject); err != nil {
		return 0, err
	}
	ok := false
	if len(current) <= MaxPasswordBytes {
		if ok, _, err = s.verify(ctx, u.PasswordHash, current); err != nil {
			return 0, err
		}
	}
	if !ok {
		if err := s.limiter.Record(ctx, rule, subject); err != nil {
			return 0, err
		}
		return 0, apperr.ErrValidation.WithField("current_password", "wrong", "Password lama salah.")
	}
	if err := s.limiter.Reset(ctx, rule, subject); err != nil {
		return 0, err
	}
	hash, err := s.hash(ctx, next)
	if err != nil {
		return 0, err
	}
	err = s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		now := s.now()
		if err := setPasswordHash(ctx, tx, u.ID, hash); err != nil {
			return err
		}
		if err := setReauth(ctx, tx, sess.ID, now); err != nil {
			return err
		}
		revoked, err = revokeOtherSessions(ctx, tx, u.ID, sess.ID, now)
		return err
	})
	return revoked, err
}

// RevokeOtherSessions is "keluar dari semua perangkat": every session but this one ends.
func (s *Service) RevokeOtherSessions(ctx context.Context, sess SessionInfo) (revoked int, err error) {
	err = s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		revoked, err = revokeOtherSessions(ctx, tx, sess.UserID, sess.ID, s.now())
		return err
	})
	return revoked, err
}

// parseContactOf reads the typed value as the kind the person chose.
func parseContactOf(kind ContactKind, value string) (Contact, error) {
	var c Contact
	var err error
	switch kind {
	case ContactEmail:
		c, err = ParseEmail(value)
	case ContactPhone:
		c, err = ParsePhone(value)
	default:
		err = errContact
	}
	if err != nil {
		msg := "Nomor HP seluler tidak valid."
		if kind == ContactEmail {
			msg = "Email tidak valid."
		}
		return Contact{}, apperr.ErrValidation.WithField("value", "invalid", msg)
	}
	return c, nil
}

// RequestContactChange sends a code to the new phone or email. Nothing changes until VerifyContactChange.
// The request counts in the OTP limit of the contact, like any other code request.
func (s *Service) RequestContactChange(ctx context.Context, userID uuid.UUID, kind ContactKind, value string) (OTPSent, error) {
	c, err := parseContactOf(kind, value)
	if err != nil {
		return OTPSent{}, err
	}
	subject := subjectKey(s.cfg.Secret, c.Value)
	if err := s.limiter.Check(ctx, s.cfg.Rules.OTP, subject); err != nil {
		return OTPSent{}, err
	}
	if err := s.limiter.Record(ctx, s.cfg.Rules.OTP, subject); err != nil {
		return OTPSent{}, err
	}
	var me, other User
	var meFound, otherFound bool
	if err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		if me, meFound, err = userByID(ctx, tx, userID); err != nil {
			return err
		}
		other, otherFound, err = userByContact(ctx, tx, c)
		return err
	}); err != nil {
		return OTPSent{}, err
	}
	if !meFound || me.Disabled {
		return OTPSent{}, ErrSessionInvalid
	}
	if otherFound && other.ID != userID {
		return OTPSent{}, ErrContactTaken
	}
	if otherFound && contactVerified(me, c) {
		return OTPSent{}, ErrContactSame
	}
	return s.sendCode(ctx, userID, c, PurposeChangeContact)
}

// VerifyContactChange checks the code and replaces the phone or email. The old value stops working for
// sign-in at once; the contact counts as proven because the code reached it.
func (s *Service) VerifyContactChange(ctx context.Context, userID uuid.UUID, kind ContactKind, value, code string) (Profile, error) {
	c, err := parseContactOf(kind, value)
	if err != nil {
		return Profile{}, err
	}
	if !validCodeShape(code) {
		return Profile{}, ErrOTPInvalid
	}
	good := false
	var taken bool
	err = s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		uid, ok, err := s.checkCode(ctx, tx, c, PurposeChangeContact, code)
		if err != nil || !ok {
			return err
		}
		if uid != userID {
			return nil // a code that was asked for by another account is not this account's
		}
		// A savepoint keeps the transaction usable if the contact was taken in the meantime.
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if err := setContact(ctx, sp, userID, c, s.now()); err != nil {
			_ = sp.Rollback(ctx)
			if isUnique(err) {
				taken = true
				return nil
			}
			return err
		}
		if err := sp.Commit(ctx); err != nil {
			return err
		}
		good = true
		return nil
	})
	if err != nil {
		return Profile{}, err
	}
	if taken {
		return Profile{}, ErrContactTaken
	}
	if !good {
		return Profile{}, ErrOTPInvalid
	}
	return s.Profile(ctx, userID)
}
