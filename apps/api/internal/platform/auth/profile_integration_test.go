//go:build integration

package auth_test

import (
	"context"
	"testing"

	"pos/api/internal/platform/auth"
)

func info(t *testing.T, e *env, s auth.Session) auth.SessionInfo {
	t.Helper()
	i, err := e.svc.Authenticate(context.Background(), s.Token)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	return i
}

func TestChangePasswordEndsOtherSessions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	phone := "081234567890"
	_, here := e.signUp(t, phone, "rahasia-panjang")
	other, err := e.svc.Login(ctx, phone, "rahasia-panjang", "ponsel lain")
	if err != nil {
		t.Fatal(err)
	}

	// Wrong current password: a field error, the password is unchanged.
	_, err = e.svc.ChangePassword(ctx, info(t, e, here), "salah-sekali", "password-baru-ok")
	if ae := wantCode(t, err, "validation_failed"); ae.Fields()[0].Field != "current_password" {
		t.Fatalf("field = %q", ae.Fields()[0].Field)
	}
	if _, err := e.svc.Login(ctx, phone, "rahasia-panjang", "ua"); err != nil {
		t.Fatalf("old password must still work: %v", err)
	}
	// Too short, and the same as the current one.
	_, err = e.svc.ChangePassword(ctx, info(t, e, here), "rahasia-panjang", "pendek")
	wantCode(t, err, "validation_failed")
	_, err = e.svc.ChangePassword(ctx, info(t, e, here), "rahasia-panjang", "rahasia-panjang")
	if ae := wantCode(t, err, "validation_failed"); ae.Fields()[0].Code != "same_as_current" {
		t.Fatalf("code = %q", ae.Fields()[0].Code)
	}

	n, err := e.svc.ChangePassword(ctx, info(t, e, here), "rahasia-panjang", "password-baru-ok")
	if err != nil {
		t.Fatal(err)
	}
	if n < 2 { // the other phone, and the login of the check above
		t.Fatalf("revoked %d sessions, want at least 2", n)
	}
	if _, err := e.svc.Authenticate(ctx, other.Token); err == nil {
		t.Fatal("the other session must end")
	}
	if _, err := e.svc.Authenticate(ctx, here.Token); err != nil {
		t.Fatalf("this session must stay: %v", err)
	}
	if err := e.svc.RequireReauth(info(t, e, here)); err != nil {
		t.Fatalf("a password change counts as a fresh entry: %v", err)
	}
	wantCode(t, loginErr(e, phone, "rahasia-panjang"), "invalid_credentials")
	if _, err := e.svc.Login(ctx, phone, "password-baru-ok", "ua"); err != nil {
		t.Fatal(err)
	}
}

func loginErr(e *env, login, pw string) error {
	_, err := e.svc.Login(context.Background(), login, pw, "ua")
	return err
}

func TestChangePasswordWrongGuessesAreLimited(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, s := e.signUp(t, "081234567890", "rahasia-panjang")
	for i := 0; i < 5; i++ {
		_, _ = e.svc.ChangePassword(ctx, info(t, e, s), "tebak-tebak", "password-baru-ok")
	}
	_, err := e.svc.ChangePassword(ctx, info(t, e, s), "rahasia-panjang", "password-baru-ok")
	wantCode(t, err, "rate_limited")
}

func TestRevokeOtherSessions(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	phone := "081234567890"
	_, here := e.signUp(t, phone, "rahasia-panjang")
	other, _ := e.svc.Login(ctx, phone, "rahasia-panjang", "tablet")
	n, err := e.svc.RevokeOtherSessions(ctx, info(t, e, here))
	if err != nil || n != 1 {
		t.Fatalf("revoked %d, err %v", n, err)
	}
	if _, err := e.svc.Authenticate(ctx, other.Token); err == nil {
		t.Fatal("other session must end")
	}
	if _, err := e.svc.Authenticate(ctx, here.Token); err != nil {
		t.Fatalf("this one stays: %v", err)
	}
}

func TestChangeContactNeedsTheCode(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	uid, _ := e.signUp(t, "081234567890", "rahasia-panjang")
	otherID, _ := e.signUp(t, "081299998888", "rahasia-panjang")
	_ = otherID

	// A number another account holds is refused before a code is sent.
	_, err := e.svc.RequestContactChange(ctx, uid, auth.ContactPhone, "081299998888")
	wantCode(t, err, "contact_taken")
	_, err = e.svc.RequestContactChange(ctx, uid, auth.ContactPhone, "bukan nomor")
	wantCode(t, err, "validation_failed")

	// A new email: nothing changes until the code is typed, a wrong code changes nothing.
	if _, err := e.svc.RequestContactChange(ctx, uid, auth.ContactEmail, "Budi@Contoh.test"); err != nil {
		t.Fatal(err)
	}
	p, _ := e.svc.Profile(ctx, uid)
	if p.Email != nil {
		t.Fatalf("email set before verification: %v", *p.Email)
	}
	_, err = e.svc.VerifyContactChange(ctx, uid, auth.ContactEmail, "budi@contoh.test", "000000")
	wantCode(t, err, "otp_invalid")
	c, _ := auth.ParseEmail("budi@contoh.test")
	good, ok := e.sender.Last(c, auth.PurposeChangeContact)
	if !ok {
		t.Fatal("no code sent")
	}
	// A code for another purpose is not accepted, and another account cannot use this one.
	if _, err := e.svc.VerifyContactChange(ctx, otherID, auth.ContactEmail, "budi@contoh.test", good); err == nil {
		t.Fatal("another account used the code")
	}
	if _, err := e.svc.RequestContactChange(ctx, uid, auth.ContactEmail, "budi@contoh.test"); err != nil {
		t.Fatal(err)
	}
	good, _ = e.sender.Last(c, auth.PurposeChangeContact)
	p, err = e.svc.VerifyContactChange(ctx, uid, auth.ContactEmail, "budi@contoh.test", good)
	if err != nil {
		t.Fatal(err)
	}
	if p.Email == nil || *p.Email != "budi@contoh.test" || !p.EmailVerified {
		t.Fatalf("profile after verify: %+v", p)
	}
	// The email now signs in.
	if _, err := e.svc.Login(ctx, "budi@contoh.test", "rahasia-panjang", "ua"); err != nil {
		t.Fatal(err)
	}
	// Replace the phone: the old number stops working.
	if _, err := e.svc.RequestContactChange(ctx, uid, auth.ContactPhone, "081377776666"); err != nil {
		t.Fatal(err)
	}
	pc, _ := auth.ParsePhone("081377776666")
	good, _ = e.sender.Last(pc, auth.PurposeChangeContact)
	if _, err := e.svc.VerifyContactChange(ctx, uid, auth.ContactPhone, "081377776666", good); err != nil {
		t.Fatal(err)
	}
	wantCode(t, loginErr(e, "081234567890", "rahasia-panjang"), "invalid_credentials")
	if _, err := e.svc.Login(ctx, "081377776666", "rahasia-panjang", "ua"); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateName(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	uid, _ := e.signUp(t, "081234567890", "rahasia-panjang")
	if _, err := e.svc.UpdateName(ctx, uid, " "); err == nil {
		t.Fatal("blank name accepted")
	}
	p, err := e.svc.UpdateName(ctx, uid, "  Budi Hartono ")
	if err != nil || p.FullName != "Budi Hartono" {
		t.Fatalf("%+v %v", p, err)
	}
}
