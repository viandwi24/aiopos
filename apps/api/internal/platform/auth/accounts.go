package auth

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/apperr"
)

// RegisterInput is the sign-up form.
type RegisterInput struct {
	FullName string
	Phone    string
	Email    string
	Password string
}

// OTPSent tells the caller where the code went and how long it works.
type OTPSent struct {
	ContactHint string // masked
	ExpiresIn   int    // seconds
}

func validatePassword(pw string) *apperr.Error {
	switch n := utf8.RuneCountInString(pw); {
	case n < MinPasswordRunes:
		return apperr.ErrValidation.WithField("password", "too_short", fmt.Sprintf("Minimal %d karakter.", MinPasswordRunes))
	case len(pw) > MaxPasswordBytes:
		return apperr.ErrValidation.WithField("password", "too_long", "Terlalu panjang.")
	}
	return nil
}

// Register creates an account and sends the first code to the phone (or to the email when there is
// no phone). The account cannot sign in until the code is verified.
func (s *Service) Register(ctx context.Context, in RegisterInput) (OTPSent, error) {
	name := strings.TrimSpace(in.FullName)
	verr := apperr.ErrValidation
	if n := utf8.RuneCountInString(name); n < 2 || n > 120 {
		verr = verr.WithField("full_name", "invalid", "Nama 2 sampai 120 karakter.")
	}
	if e := validatePassword(in.Password); e != nil {
		verr = verr.WithField("password", e.Fields()[0].Code, e.Fields()[0].Message)
	}
	var phone, email *Contact
	if strings.TrimSpace(in.Phone) != "" {
		c, err := ParsePhone(in.Phone)
		if err != nil {
			verr = verr.WithField("phone", "invalid", "Nomor HP tidak valid.")
		} else {
			phone = &c
		}
	}
	if strings.TrimSpace(in.Email) != "" {
		c, err := ParseEmail(in.Email)
		if err != nil {
			verr = verr.WithField("email", "invalid", "Email tidak valid.")
		} else {
			email = &c
		}
	}
	if phone == nil && email == nil && len(verr.Fields()) == 0 {
		verr = verr.WithField("phone", "required", "Isi nomor HP atau email.")
	}
	if len(verr.Fields()) > 0 {
		return OTPSent{}, verr
	}

	target := email
	if phone != nil {
		target = phone
	}
	if err := s.limiter.Check(ctx, s.cfg.Rules.OTP, subjectKey(s.cfg.Secret, target.Value)); err != nil {
		return OTPSent{}, err
	}

	hash, err := s.hash(ctx, in.Password)
	if err != nil {
		return OTPSent{}, err
	}
	u := User{ID: uuid.Must(uuid.NewV7()), PasswordHash: hash, FullName: name}
	if phone != nil {
		u.Phone = &phone.Value
	}
	if email != nil {
		u.Email = &email.Value
	}
	err = s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return insertUser(ctx, tx, u)
	})
	if isUnique(err) {
		return OTPSent{}, ErrAccountExists
	}
	if err != nil {
		return OTPSent{}, err
	}
	return s.sendCode(ctx, u.ID, *target, PurposeVerifyContact)
}

// RequestOTP sends (again) the verification code. It answers the same way whether or not the
// account exists or is already verified, so it cannot be used to discover accounts; the limit
// counts every request for the same reason.
func (s *Service) RequestOTP(ctx context.Context, login string) (OTPSent, error) {
	return s.requestCode(ctx, login, PurposeVerifyContact)
}

// ForgotPassword sends the recovery code, with the same non-disclosure rules as RequestOTP.
func (s *Service) ForgotPassword(ctx context.Context, login string) (OTPSent, error) {
	return s.requestCode(ctx, login, PurposeResetPassword)
}

func (s *Service) requestCode(ctx context.Context, login string, p Purpose) (OTPSent, error) {
	c, err := ParseLogin(login)
	if err != nil {
		return OTPSent{}, apperr.ErrValidation.WithField("login", "invalid", "Nomor HP atau email tidak valid.")
	}
	subject := subjectKey(s.cfg.Secret, c.Value)
	if err := s.limiter.Check(ctx, s.cfg.Rules.OTP, subject); err != nil {
		return OTPSent{}, err
	}
	if err := s.limiter.Record(ctx, s.cfg.Rules.OTP, subject); err != nil {
		return OTPSent{}, err
	}
	var u User
	var found bool
	if err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) (err error) {
		u, found, err = userByContact(ctx, tx, c)
		return err
	}); err != nil {
		return OTPSent{}, err
	}
	eligible := found && !u.Disabled
	if p == PurposeVerifyContact {
		eligible = eligible && !contactVerified(u, c)
	} else {
		eligible = eligible && u.Verified()
	}
	if !eligible {
		return OTPSent{ContactHint: c.Masked(), ExpiresIn: int(s.cfg.OTPTTL.Seconds())}, nil
	}
	return s.sendCode(ctx, u.ID, c, p)
}

func contactVerified(u User, c Contact) bool {
	if c.Kind == ContactPhone {
		return u.PhoneVerified
	}
	return u.EmailVerified
}

// sendCode stores a fresh challenge (replacing older ones) and hands the code to the sender. The
// sender runs after the commit: a failed delivery never leaves a code the person cannot have.
func (s *Service) sendCode(ctx context.Context, userID uuid.UUID, c Contact, p Purpose) (OTPSent, error) {
	code := s.cfg.FixedOTP
	if code == "" {
		code = newCode()
	}
	id := uuid.Must(uuid.NewV7())
	now := s.now()
	err := s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := closeChallenges(ctx, tx, c, p, now); err != nil {
			return err
		}
		return insertChallenge(ctx, tx, id, userID, c, p, otpHash(s.cfg.Secret, id, code), now, now.Add(s.cfg.OTPTTL))
	})
	if err != nil {
		return OTPSent{}, err
	}
	if err := s.sender.Send(ctx, c, p, code); err != nil {
		return OTPSent{}, ErrOTPDelivery.Wrap(err)
	}
	return OTPSent{ContactHint: c.Masked(), ExpiresIn: int(s.cfg.OTPTTL.Seconds())}, nil
}

// checkCode validates a code inside tx. A wrong guess must be saved even though the request fails,
// so it reports "wrong" through the bool and lets the caller commit before returning the error.
func (s *Service) checkCode(ctx context.Context, tx pgx.Tx, c Contact, p Purpose, code string) (userID uuid.UUID, ok bool, err error) {
	ch, found, err := openChallenge(ctx, tx, c, p)
	if err != nil || !found {
		return uuid.Nil, false, err
	}
	now := s.now()
	if !now.Before(ch.ExpiresAt) || ch.Attempts >= s.cfg.OTPMaxAttempts {
		return uuid.Nil, false, nil
	}
	if !hmacEqual(otpHash(s.cfg.Secret, ch.ID, code), ch.CodeHash) {
		return uuid.Nil, false, bumpChallenge(ctx, tx, ch.ID)
	}
	if err := consumeChallenge(ctx, tx, ch.ID, now); err != nil {
		return uuid.Nil, false, err
	}
	return ch.UserID, true, nil
}

// Session is a freshly created session; Token goes into the cookie and is never stored.
type Session struct {
	Token     string
	ID        uuid.UUID
	UserID    uuid.UUID
	ExpiresAt time.Time
}

// VerifyOTP proves the contact with its code and signs the person in.
func (s *Service) VerifyOTP(ctx context.Context, login, code, userAgent string) (Session, error) {
	c, err := ParseLogin(login)
	if err != nil {
		return Session{}, ErrOTPInvalid
	}
	var sess Session
	good := false
	err = s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		uid, ok, err := s.checkCode(ctx, tx, c, PurposeVerifyContact, code)
		if err != nil || !ok {
			return err
		}
		u, found, err := userByID(ctx, tx, uid)
		if err != nil || !found {
			return err
		}
		if u.Disabled {
			return ErrDisabled
		}
		if err := markVerified(ctx, tx, uid, c.Kind, s.now()); err != nil {
			return err
		}
		sess, err = s.newSession(ctx, tx, uid, userAgent)
		good = err == nil
		return err
	})
	if err != nil {
		return Session{}, err
	}
	if !good {
		return Session{}, ErrOTPInvalid
	}
	return sess, nil
}

// ResetPassword sets a new password with the recovery code and ends every session of the account.
func (s *Service) ResetPassword(ctx context.Context, login, code, newPassword string) error {
	if e := validatePassword(newPassword); e != nil {
		return apperr.ErrValidation.WithField("new_password", e.Fields()[0].Code, e.Fields()[0].Message)
	}
	c, err := ParseLogin(login)
	if err != nil {
		return ErrOTPInvalid
	}
	if !validCodeShape(code) {
		return ErrOTPInvalid // cannot be right: do not spend a hash on it
	}
	hash, err := s.hash(ctx, newPassword)
	if err != nil {
		return err
	}
	good := false
	err = s.runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		uid, ok, err := s.checkCode(ctx, tx, c, PurposeResetPassword, code)
		if err != nil || !ok {
			return err
		}
		now := s.now()
		if err := setPasswordHash(ctx, tx, uid, hash); err != nil {
			return err
		}
		// Having the code proves the contact too.
		if err := markVerified(ctx, tx, uid, c.Kind, now); err != nil {
			return err
		}
		good = true
		return revokeUserSessions(ctx, tx, uid, now)
	})
	if err != nil {
		return err
	}
	if !good {
		return ErrOTPInvalid
	}
	return nil
}
