//go:build integration

package auth_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/tenant"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type env struct {
	db     *dbtest.DB
	run    *tenant.Runner
	svc    *auth.Service
	sender *auth.CaptureSender
	clk    *clock
	cfg    auth.Config
}

var secret = []byte(strings.Repeat("k", 32))

func newEnv(t *testing.T, mut ...func(*auth.Config)) *env {
	t.Helper()
	d := dbtest.New(t)
	e := &env{db: d, run: tenant.New(d.App), sender: &auth.CaptureSender{}, clk: &clock{t: time.Now().UTC().Truncate(time.Second)}}
	e.cfg = auth.Config{Secret: secret, Argon: auth.TestArgon, Now: e.clk.Now}
	for _, m := range mut {
		m(&e.cfg)
	}
	svc, err := auth.New(e.run, e.sender, nil, e.cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	return e
}

func code(t *testing.T, e *env, login string, p auth.Purpose) string {
	t.Helper()
	c, err := auth.ParseLogin(login)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := e.sender.Last(c, p)
	if !ok {
		t.Fatalf("no %s code was sent to %s", p, login)
	}
	return v
}

// signUp registers, verifies and returns the user id with a live session.
func (e *env) signUp(t *testing.T, phone, password string) (uuid.UUID, auth.Session) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.svc.Register(ctx, auth.RegisterInput{FullName: "Budi Santoso", Phone: phone, Password: password}); err != nil {
		t.Fatalf("register: %v", err)
	}
	s, err := e.svc.VerifyOTP(ctx, phone, code(t, e, phone, auth.PurposeVerifyContact), "test")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	return s.UserID, s
}

func wantCode(t *testing.T, err error, want string) *apperr.Error {
	t.Helper()
	ae, ok := apperr.As(err)
	if !ok || ae.Code() != want {
		t.Fatalf("error = %v, want code %s", err, want)
	}
	return ae
}

func TestRegisterVerifyLoginLogout(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	phone := "0812 3456 7890"

	sent, err := e.svc.Register(ctx, auth.RegisterInput{FullName: "Budi Santoso", Phone: phone, Password: "rahasia-panjang"})
	if err != nil {
		t.Fatal(err)
	}
	if sent.ContactHint != "0812****7890" || sent.ExpiresIn != 600 {
		t.Fatalf("hint/ttl: %+v", sent)
	}

	// Not verified: a right password is still refused, with a code the app can act on.
	_, err = e.svc.Login(ctx, phone, "rahasia-panjang", "ua")
	wantCode(t, err, "account_not_verified")

	// A wrong code is refused and does not verify.
	_, err = e.svc.VerifyOTP(ctx, phone, "000000", "ua")
	wantCode(t, err, "otp_invalid")

	sess, err := e.svc.VerifyOTP(ctx, phone, code(t, e, phone, auth.PurposeVerifyContact), "ua")
	if err != nil || sess.Token == "" {
		t.Fatalf("verify: %v", err)
	}
	// The code works once.
	_, err = e.svc.VerifyOTP(ctx, phone, code(t, e, phone, auth.PurposeVerifyContact), "ua")
	wantCode(t, err, "otp_invalid")

	info, err := e.svc.Authenticate(ctx, sess.Token)
	if err != nil || info.UserID != sess.UserID || info.ID != sess.ID {
		t.Fatalf("authenticate: %+v %v", info, err)
	}

	// Only the hash of the token is stored.
	var n int
	if err := e.db.Owner.QueryRow(ctx, `select count(*) from sessions where token_hash = $1`, []byte(sess.Token)).Scan(&n); err != nil || n != 0 {
		t.Fatalf("clear token stored? n=%d err=%v", n, err)
	}

	// Login with the phone typed another way, and with the password.
	s2, err := e.svc.Login(ctx, "+6281234567890", "rahasia-panjang", "ua")
	if err != nil || s2.ID == sess.ID {
		t.Fatalf("login: %v", err)
	}
	if err := e.svc.Logout(ctx, s2.ID); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Authenticate(ctx, s2.Token)
	wantCode(t, err, "session_invalid")
	if _, err := e.svc.Authenticate(ctx, sess.Token); err != nil {
		t.Fatalf("logging out one session must not end another: %v", err)
	}

	// Wrong password and unknown account look the same.
	_, err = e.svc.Login(ctx, phone, "salah-salah", "ua")
	wantCode(t, err, "invalid_credentials")
	_, err = e.svc.Login(ctx, "0899 0000 0000", "apa-saja-ini", "ua")
	wantCode(t, err, "invalid_credentials")
	_, err = e.svc.Login(ctx, "bukan nomor", "apa-saja-ini", "ua")
	wantCode(t, err, "invalid_credentials")
}

func TestRegisterValidationAndDuplicates(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, err := e.svc.Register(ctx, auth.RegisterInput{FullName: "B", Password: "pendek"})
	ae := wantCode(t, err, "validation_failed")
	fields := map[string]bool{}
	for _, f := range ae.Fields() {
		fields[f.Field] = true
	}
	if !fields["full_name"] || !fields["password"] {
		t.Fatalf("fields: %+v", ae.Fields())
	}
	_, err = e.svc.Register(ctx, auth.RegisterInput{FullName: "Budi", Password: "rahasia-panjang"})
	wantCode(t, err, "validation_failed") // no contact at all
	_, err = e.svc.Register(ctx, auth.RegisterInput{FullName: "Budi", Phone: "123", Email: "bukan email", Password: "rahasia-panjang"})
	ae = wantCode(t, err, "validation_failed")
	if len(ae.Fields()) != 2 {
		t.Fatalf("want phone and email errors: %+v", ae.Fields())
	}

	e.signUp(t, "081234567890", "rahasia-panjang")
	_, err = e.svc.Register(ctx, auth.RegisterInput{FullName: "Lain", Phone: "+62 812 3456 7890", Password: "rahasia-panjang"})
	wantCode(t, err, "account_exists")
	_, err = e.svc.Register(ctx, auth.RegisterInput{FullName: "Email", Email: "Budi@Example.test", Password: "rahasia-panjang"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Register(ctx, auth.RegisterInput{FullName: "Email 2", Email: "budi@example.TEST", Password: "rahasia-panjang"})
	wantCode(t, err, "account_exists")
}

func TestEmailAccountVerifiesAndLogsIn(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Register(ctx, auth.RegisterInput{FullName: "Sari", Email: "sari@example.test", Password: "rahasia-panjang"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.VerifyOTP(ctx, "sari@example.test", code(t, e, "sari@example.test", auth.PurposeVerifyContact), "ua"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Login(ctx, "SARI@example.test", "rahasia-panjang", "ua"); err != nil {
		t.Fatal(err)
	}
}

func TestOTPRules(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	phone := "081234567890"
	if _, err := e.svc.Register(ctx, auth.RegisterInput{FullName: "Budi", Phone: phone, Password: "rahasia-panjang"}); err != nil {
		t.Fatal(err)
	}
	first := code(t, e, phone, auth.PurposeVerifyContact)

	// A new request replaces the old code.
	if _, err := e.svc.RequestOTP(ctx, phone); err != nil {
		t.Fatal(err)
	}
	second := code(t, e, phone, auth.PurposeVerifyContact)
	if first != second {
		_, err := e.svc.VerifyOTP(ctx, phone, first, "ua")
		wantCode(t, err, "otp_invalid")
	}

	// Five wrong guesses burn the code: even the right one fails afterwards.
	wrong := "000000"
	if second == wrong {
		wrong = "111111"
	}
	for i := 0; i < 5; i++ {
		_, err := e.svc.VerifyOTP(ctx, phone, wrong, "ua")
		wantCode(t, err, "otp_invalid")
	}
	_, err := e.svc.VerifyOTP(ctx, phone, second, "ua")
	wantCode(t, err, "otp_invalid")

	// Rate limit: Register counted no request itself, RequestOTP counted one above; 3 per 10 minutes.
	if _, err := e.svc.RequestOTP(ctx, phone); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RequestOTP(ctx, phone); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.RequestOTP(ctx, phone)
	ae := wantCode(t, err, "rate_limited")
	if ae.RetryAfter() < 1 || ae.RetryAfter() > 600 {
		t.Fatalf("retry-after %d", ae.RetryAfter())
	}
	e.clk.Add(10*time.Minute + time.Second)
	if _, err := e.svc.RequestOTP(ctx, phone); err != nil {
		t.Fatalf("after the window the limit must lift: %v", err)
	}

	// Expiry.
	fresh := code(t, e, phone, auth.PurposeVerifyContact)
	e.clk.Add(10*time.Minute + time.Second)
	_, err = e.svc.VerifyOTP(ctx, phone, fresh, "ua")
	wantCode(t, err, "otp_invalid")
}

func TestOTPRequestDoesNotRevealAccounts(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.signUp(t, "081234567890", "rahasia-panjang")
	before := len(e.sender.Sent)

	known, err1 := e.svc.RequestOTP(ctx, "081234567890") // already verified
	unknown, err2 := e.svc.RequestOTP(ctx, "089900001111")
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if known.ExpiresIn != unknown.ExpiresIn {
		t.Fatal("shape differs")
	}
	if len(e.sender.Sent) != before {
		t.Fatal("no code may be sent for a verified or unknown contact")
	}
	if _, err := e.svc.ForgotPassword(ctx, "089900001111"); err != nil || len(e.sender.Sent) != before {
		t.Fatalf("forgot for an unknown account must answer normally and send nothing: %v", err)
	}
}

func TestOTPDeliveryFailureIsReported(t *testing.T) {
	e := newEnv(t)
	e.sender.Err = errors.New("provider down")
	_, err := e.svc.Register(context.Background(), auth.RegisterInput{FullName: "Budi", Phone: "081234567890", Password: "rahasia-panjang"})
	wantCode(t, err, "otp_delivery_failed")
}

func TestFixedOTPForStaging(t *testing.T) {
	e := newEnv(t, func(c *auth.Config) { c.FixedOTP = "123456" })
	ctx := context.Background()
	if _, err := e.svc.Register(ctx, auth.RegisterInput{FullName: "Budi", Phone: "081234567890", Password: "rahasia-panjang"}); err != nil {
		t.Fatal(err)
	}
	if got := code(t, e, "081234567890", auth.PurposeVerifyContact); got != "123456" {
		t.Fatalf("fixed code not used: %s", got)
	}
	if _, err := e.svc.VerifyOTP(ctx, "081234567890", "123456", "ua"); err != nil {
		t.Fatal(err)
	}
	var stored int
	if err := e.db.Owner.QueryRow(ctx, `select count(*) from otp_challenges where code_hash = convert_to('123456', 'UTF8')`).Scan(&stored); err != nil || stored != 0 {
		t.Fatal("codes must never be stored in clear")
	}
}

func TestLoginRateLimitAndBackoff(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	phone := "081234567890"
	e.signUp(t, phone, "rahasia-panjang")

	for i := 0; i < 5; i++ {
		_, err := e.svc.Login(ctx, phone, "salah-salah", "ua")
		wantCode(t, err, "invalid_credentials")
	}
	// Locked: even the right password is refused, and the answer says how long.
	_, err := e.svc.Login(ctx, phone, "rahasia-panjang", "ua")
	ae := wantCode(t, err, "rate_limited")
	if ae.RetryAfter() < 59 || ae.RetryAfter() > 60 {
		t.Fatalf("first lock should be 1 minute, retry-after %d", ae.RetryAfter())
	}
	// Other accounts are not affected.
	_, err = e.svc.Login(ctx, "089900001111", "apa-saja-ini", "ua")
	wantCode(t, err, "invalid_credentials")

	e.clk.Add(61 * time.Second)
	_, err = e.svc.Login(ctx, phone, "salah-lagi", "ua") // sixth failure: lock doubles
	wantCode(t, err, "invalid_credentials")
	_, err = e.svc.Login(ctx, phone, "rahasia-panjang", "ua")
	ae = wantCode(t, err, "rate_limited")
	if ae.RetryAfter() < 119 || ae.RetryAfter() > 120 {
		t.Fatalf("second lock should be 2 minutes, retry-after %d", ae.RetryAfter())
	}

	e.clk.Add(121 * time.Second)
	if _, err := e.svc.Login(ctx, phone, "rahasia-panjang", "ua"); err != nil {
		t.Fatalf("right password after the lock: %v", err)
	}
	// A successful login forgets the failures.
	for i := 0; i < 4; i++ {
		_, err := e.svc.Login(ctx, phone, "salah-salah", "ua")
		wantCode(t, err, "invalid_credentials")
	}
}

func TestLoginFailuresForgottenAfterWindow(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.signUp(t, "081234567890", "rahasia-panjang")
	for i := 0; i < 5; i++ {
		_, _ = e.svc.Login(ctx, "081234567890", "salah-salah", "ua")
	}
	e.clk.Add(16 * time.Minute)
	if _, err := e.svc.Login(ctx, "081234567890", "rahasia-panjang", "ua"); err != nil {
		t.Fatalf("lock must lift after 15 minutes: %v", err)
	}
}

func TestAttemptsTableHoldsNoContacts(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, _ = e.svc.Login(ctx, "081234567890", "salah-salah", "ua")
	var subject string
	if err := e.db.Owner.QueryRow(ctx, `select subject from auth_attempts limit 1`).Scan(&subject); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(subject, "8123") || len(subject) != 64 {
		t.Fatalf("subject must be an opaque hash: %q", subject)
	}
}

func TestSessionLifetime(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, s := e.signUp(t, "081234567890", "rahasia-panjang")

	// Activity every 5 days keeps a session alive well past the 7 day idle limit (day 25)...
	for i := 0; i < 5; i++ {
		e.clk.Add(5 * 24 * time.Hour)
		if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
			t.Fatalf("active session died on day %d: %v", (i+1)*5, err)
		}
	}
	// ...but the absolute limit of 30 days still ends it.
	e.clk.Add(6 * 24 * time.Hour)
	_, err := e.svc.Authenticate(ctx, s.Token)
	wantCode(t, err, "session_invalid")
}

func TestSessionIdleTimeout(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, s := e.signUp(t, "081234567890", "rahasia-panjang")
	e.clk.Add(7*24*time.Hour - time.Minute)
	if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
		t.Fatalf("just under 7 days idle must work: %v", err)
	}
	e.clk.Add(7*24*time.Hour + time.Minute)
	_, err := e.svc.Authenticate(ctx, s.Token)
	wantCode(t, err, "session_invalid")
}

func TestSessionTouchIsThrottled(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, s := e.signUp(t, "081234567890", "rahasia-panjang")
	seen := func() time.Time {
		var ts time.Time
		if err := e.db.Owner.QueryRow(ctx, `select last_seen_at from sessions where id = $1`, s.ID).Scan(&ts); err != nil {
			t.Fatal(err)
		}
		return ts
	}
	start := seen()
	e.clk.Add(30 * time.Second)
	if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
		t.Fatal(err)
	}
	if !seen().Equal(start) {
		t.Fatal("a request within a minute must not write")
	}
	e.clk.Add(40 * time.Second)
	if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
		t.Fatal(err)
	}
	if !seen().After(start) {
		t.Fatal("after a minute the touch must be written")
	}
}

func TestDisabledAccountLosesItsSessions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	uid, s := e.signUp(t, "081234567890", "rahasia-panjang")
	if _, err := e.db.Owner.Exec(ctx, `update users set disabled_at = now() where id = $1`, uid); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Authenticate(ctx, s.Token)
	wantCode(t, err, "session_invalid")
	_, err = e.svc.Login(ctx, "081234567890", "rahasia-panjang", "ua")
	wantCode(t, err, "account_disabled")
}

func TestAuthenticateRejectsGarbage(t *testing.T) {
	e := newEnv(t)
	for _, tok := range []string{"", "x", strings.Repeat("a", 500), "pdv_abc"} {
		_, err := e.svc.Authenticate(context.Background(), tok)
		wantCode(t, err, "session_invalid")
	}
}

func TestReauthWindow(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, s := e.signUp(t, "081234567890", "rahasia-panjang")
	info, err := e.svc.Authenticate(ctx, s.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RequireReauth(info); err != nil {
		t.Fatalf("fresh session must not ask: %v", err)
	}
	e.clk.Add(16 * time.Minute)
	info, _ = e.svc.Authenticate(ctx, s.Token)
	wantCode(t, e.svc.RequireReauth(info), "reauth_required")

	wantCode(t, e.svc.Reauth(ctx, info, "salah-salah"), "invalid_credentials")
	wantCode(t, e.svc.RequireReauth(info), "reauth_required")
	if err := e.svc.Reauth(ctx, info, "rahasia-panjang"); err != nil {
		t.Fatal(err)
	}
	info, _ = e.svc.Authenticate(ctx, s.Token)
	if err := e.svc.RequireReauth(info); err != nil {
		t.Fatalf("after re-entering the password: %v", err)
	}

	// Wrong reauth passwords count against the same limit as login.
	for i := 0; i < 5; i++ {
		_ = e.svc.Reauth(ctx, info, "salah-salah")
	}
	wantCode(t, e.svc.Reauth(ctx, info, "rahasia-panjang"), "rate_limited")
}

func TestPasswordResetEndsSessions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	phone := "081234567890"
	_, s := e.signUp(t, phone, "rahasia-panjang")

	if _, err := e.svc.ForgotPassword(ctx, phone); err != nil {
		t.Fatal(err)
	}
	// A verification code cannot reset a password, and vice versa.
	reset := code(t, e, phone, auth.PurposeResetPassword)
	if err := e.svc.ResetPassword(ctx, phone, "000000", "password-baru-ok"); err == nil && reset != "000000" {
		t.Fatal("wrong code accepted")
	}
	wantCode(t, e.svc.ResetPassword(ctx, phone, reset, "pendek"), "validation_failed")
	// The failed attempts above used one guess; the code still works.
	if err := e.svc.ResetPassword(ctx, phone, reset, "password-baru-ok"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, e.svc.ResetPassword(ctx, phone, reset, "password-lain-ok"), "otp_invalid")

	_, err := e.svc.Authenticate(ctx, s.Token)
	wantCode(t, err, "session_invalid")
	_, err = e.svc.Login(ctx, phone, "rahasia-panjang", "ua")
	wantCode(t, err, "invalid_credentials")
	if _, err := e.svc.Login(ctx, phone, "password-baru-ok", "ua"); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyCodeCannotResetPassword(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	phone := "081234567890"
	if _, err := e.svc.Register(ctx, auth.RegisterInput{FullName: "Budi", Phone: phone, Password: "rahasia-panjang"}); err != nil {
		t.Fatal(err)
	}
	c := code(t, e, phone, auth.PurposeVerifyContact)
	wantCode(t, e.svc.ResetPassword(ctx, phone, c, "password-baru-ok"), "otp_invalid")
	if _, err := e.svc.VerifyOTP(ctx, phone, c, "ua"); err != nil {
		t.Fatalf("the verification code must be untouched by the failed reset: %v", err)
	}
}

// A reset request whose code cannot be right is refused before any password hashing happens.
func TestResetPasswordRefusesMalformedCodeCheaply(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	phone := "081234567891"
	e.signUp(t, phone, "rahasia-panjang")
	if _, err := e.svc.ForgotPassword(ctx, phone); err != nil {
		t.Fatal(err)
	}
	reset := code(t, e, phone, auth.PurposeResetPassword)
	for _, bad := range []string{"", "abc", "12345", "1234567", "12345a"} {
		wantCode(t, e.svc.ResetPassword(ctx, phone, bad, "password-baru-ok"), "otp_invalid")
	}
	// None of that burnt a guess: the real code still works.
	if err := e.svc.ResetPassword(ctx, phone, reset, "password-baru-ok"); err != nil {
		t.Fatal(err)
	}
}

// With every hash slot taken, an unauthenticated request gets 503 server_busy with Retry-After
// instead of piling more argon2 memory onto the server.
func TestPasswordHashingIsBoundedAndSaysBusy(t *testing.T) {
	e := newEnv(t, func(c *auth.Config) {
		c.Argon = auth.DefaultArgon // slow enough to keep the only slot busy
		c.ArgonSlots = 1
		c.ArgonWait = 10 * time.Millisecond
	})
	ctx := context.Background()
	var wg sync.WaitGroup
	var busy, ok int32
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := e.svc.Login(ctx, "081200000000", "salah-salah-salah", "ua")
			mu.Lock()
			defer mu.Unlock()
			if ae, isApp := apperr.As(err); isApp && ae.Code() == "server_busy" {
				if ae.Status() != 503 || ae.RetryAfter() == 0 {
					t.Errorf("busy answer: status %d retry-after %d", ae.Status(), ae.RetryAfter())
				}
				busy++
			} else if isApp && ae.Code() == "invalid_credentials" {
				ok++
			} else {
				t.Errorf("unexpected error: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if busy == 0 || ok == 0 {
		t.Fatalf("expected some requests served and some turned away, got served %d busy %d", ok, busy)
	}
}
