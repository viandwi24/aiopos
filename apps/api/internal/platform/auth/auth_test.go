package auth

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPasswordHashAndVerify(t *testing.T) {
	h, err := HashPassword(TestArgon, "kata sandi panjang")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("not a PHC string: %s", h)
	}
	ok, p, err := VerifyPassword(h, "kata sandi panjang")
	if err != nil || !ok {
		t.Fatalf("right password rejected: ok=%v err=%v", ok, err)
	}
	if p.MemoryKiB != 64 || p.Time != 1 {
		t.Fatalf("params not read back: %+v", p)
	}
	if ok, _, _ := VerifyPassword(h, "salah"); ok {
		t.Fatal("wrong password accepted")
	}
	h2, _ := HashPassword(TestArgon, "kata sandi panjang")
	if h == h2 {
		t.Fatal("two hashes of one password must differ (random salt)")
	}
}

func TestVerifyPasswordRejectsMalformedAndHostileHashes(t *testing.T) {
	for _, bad := range []string{
		"", "plain", "$argon2id$v=19$m=64,t=1,p=1$AAAA", "$bcrypt$v=19$m=64,t=1,p=1$AAAA$AAAA",
		"$argon2id$v=18$m=64,t=1,p=1$AAAA$AAAA",
		"$argon2id$v=19$m=99999999,t=1,p=1$AAAA$AAAA", // would allocate ~95 GiB
		"$argon2id$v=19$m=64,t=0,p=1$AAAA$AAAA",
		"$argon2id$v=19$m=64,t=1,p=1$!!$AAAA",
	} {
		if _, _, err := VerifyPassword(bad, "x"); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestNeedsRehash(t *testing.T) {
	if !NeedsRehash(TestArgon, DefaultArgon) {
		t.Fatal("weaker stored hash must be upgraded")
	}
	if NeedsRehash(DefaultArgon, DefaultArgon) || NeedsRehash(DefaultArgon, TestArgon) {
		t.Fatal("equal or stronger stored hash must be kept")
	}
}

func TestTokens(t *testing.T) {
	a, b := newSessionToken(), newSessionToken()
	if a == b || len(a) < 43 {
		t.Fatalf("session tokens must be unique 256-bit values: %q %q", a, b)
	}
	if string(hashSessionToken(a)) == string(hashSessionToken(b)) || len(hashSessionToken(a)) != 32 {
		t.Fatal("hash must be sha256 and differ per token")
	}
	tok, hash := NewDeviceToken()
	if !IsDeviceToken(tok) || IsDeviceToken(a) {
		t.Fatalf("device prefix: %q", tok)
	}
	if HashDeviceToken(tok) != hash || len(hash) != 64 || strings.Contains(hash, tok) {
		t.Fatal("device hash mismatch")
	}
}

func TestCSRFTokenIsBoundToSessionAndSecret(t *testing.T) {
	secret := []byte(strings.Repeat("s", 32))
	s1, s2 := uuid.New(), uuid.New()
	tok := CSRFToken(secret, s1)
	if !ValidCSRF(secret, s1, tok) {
		t.Fatal("own token rejected")
	}
	if ValidCSRF(secret, s2, tok) || ValidCSRF([]byte(strings.Repeat("t", 32)), s1, tok) || ValidCSRF(secret, s1, "") {
		t.Fatal("token must not work for another session, another secret, or empty")
	}
}

func TestParseLogin(t *testing.T) {
	phone := map[string]string{
		"081234567890":        "+6281234567890",
		"+62 812-3456-7890":   "+6281234567890",
		"6281234567890":       "+6281234567890",
		"(0812) 3456 7890":    "+6281234567890",
		"  +6281234567890  ":  "+6281234567890",
		"0895 3000 0001":      "+6289530000001",
		"+62-852-1111-222333": "",
	}
	for in, want := range phone {
		c, err := ParseLogin(in)
		if want == "" {
			if err == nil {
				t.Errorf("%q accepted as %v", in, c)
			}
			continue
		}
		if err != nil || c.Kind != ContactPhone || c.Value != want {
			t.Errorf("%q -> %+v, %v; want %s", in, c, err, want)
		}
	}
	for _, bad := range []string{"", "0212345678", "+1 415 555 0100", "08123", "abc", "0812-abc-7890", "081234567890123456"} {
		if _, err := ParseLogin(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	c, err := ParseLogin(" Budi.Santoso@Example.TEST ")
	if err != nil || c.Kind != ContactEmail || c.Value != "budi.santoso@example.test" {
		t.Errorf("email: %+v %v", c, err)
	}
	for _, bad := range []string{"a@", "@b.test", "Budi <b@example.test>", "a b@example.test"} {
		if _, err := ParseLogin(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestContactMasked(t *testing.T) {
	if got := (Contact{ContactPhone, "+6281234567890"}).Masked(); got != "0812****7890" {
		t.Fatal(got)
	}
	if got := (Contact{ContactEmail, "budi@example.test"}).Masked(); got != "b***@example.test" {
		t.Fatal(got)
	}
}

// The permission matrix is the table of docs/architecture/auth-and-roles.md section 4. Reading the
// document here keeps code and document from drifting apart.
func TestMatrixMatchesDocumentedTable(t *testing.T) {
	raw, err := os.ReadFile("../../../../../docs/architecture/auth-and-roles.md")
	if err != nil {
		t.Skipf("docs not found (running outside the repository): %v", err)
	}
	row := regexp.MustCompile("^\\| `([a-z_.]+)` \\|[^|]*\\|([^|]*)\\|([^|]*)\\|([^|]*)\\|([^|]*)\\|$")
	seen := map[Permission]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		m := row.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		p := Permission(m[1])
		seen[p] = true
		if !p.Known() {
			t.Errorf("%s is in the document but not in the code", p)
			continue
		}
		for i, r := range []Role{RoleOwner, RoleManager, RoleSupervisor, RoleCashier} {
			cell := strings.TrimSpace(m[2+i])
			want := cell == "✓" || strings.HasPrefix(cell, "batas")
			if p == ReportView && r == RoleSupervisor {
				if RoleHas(r, ReportView) || !RoleHas(r, ReportViewOwnShift) {
					t.Errorf("supervisor must hold report.view_own_shift, not report.view")
				}
				continue
			}
			if got := RoleHas(r, p); got != want {
				t.Errorf("%s for %s: code %v, document %q", p, r, got, cell)
			}
		}
	}
	for p := range matrix {
		if !seen[p] {
			t.Errorf("%s is in the code but not in the document", p)
		}
	}
	if len(seen) != len(matrix) {
		t.Errorf("read %d permissions from the document, want %d", len(seen), len(matrix))
	}
}

func TestEffectivePermissions(t *testing.T) {
	cashier := Effective(RoleCashier, nil, nil)
	if !cashier.Has(OrderCreate) || cashier.Has(OrderRefund) {
		t.Fatal("cashier defaults wrong")
	}
	boosted := Effective(RoleCashier, []string{"order.refund", "no.such.permission"}, []string{"order.create"})
	if !boosted.Has(OrderRefund) || boosted.Has(OrderCreate) || len(boosted) != len(cashier) {
		t.Fatalf("add/remove not applied or unknown name granted: %v", boosted.Sorted())
	}
	owner := Effective(RoleOwner, nil, []string{"data.export", "staff.manage"})
	if !owner.Has(DataExport) || !owner.Has(StaffManage) {
		t.Fatal("the owner's rights cannot be reduced")
	}
	if got := Effective(Role("ghost"), nil, nil); len(got) != 0 {
		t.Fatal("unknown role must hold nothing")
	}
	if !Effective(RoleSupervisor, nil, nil).Has(ReportViewOwnShift) || Effective(RoleSupervisor, nil, nil).Has(ReportView) {
		t.Fatal("supervisor sees only the own shift report")
	}
}

func TestGrantAndModifyRules(t *testing.T) {
	mgr := Effective(RoleManager, nil, nil)
	if !CanGrant(mgr, []string{"order.refund", "catalog.manage"}) {
		t.Fatal("manager may grant what the manager has")
	}
	if CanGrant(mgr, []string{"settings.manage"}) || CanGrant(mgr, []string{"data.export"}) {
		t.Fatal("manager must not grant what the manager lacks")
	}
	if CanGrant(mgr, []string{"made.up"}) {
		t.Fatal("unknown permission must not be grantable")
	}
	if !CanModifyMember(RoleOwner, RoleOwner) || !CanModifyMember(RoleOwner, RoleCashier) {
		t.Fatal("owner may modify anyone")
	}
	if CanModifyMember(RoleManager, RoleOwner) || CanModifyMember(RoleSupervisor, RoleOwner) {
		t.Fatal("nobody but an owner may touch an owner")
	}
	if !CanModifyMember(RoleManager, RoleCashier) || CanModifyMember(Role("x"), RoleCashier) {
		t.Fatal("manager manages staff; unknown actor manages nobody")
	}
}

func TestPrincipalContext(t *testing.T) {
	if _, ok := PrincipalFrom(context.Background()); ok {
		t.Fatal("empty context has no principal")
	}
	p := Principal{Kind: KindUser, UserID: uuid.New(), Perms: Effective(RoleManager, nil, nil)}
	got, ok := PrincipalFrom(WithPrincipal(context.Background(), p))
	if !ok || got.UserID != p.UserID || !got.Can(CatalogManage) || got.Can(SettingsManage) {
		t.Fatalf("principal round trip: %+v", got)
	}
}

// ---- limiter ----

func at(min float64) time.Time {
	return time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC).Add(time.Duration(min * float64(time.Minute)))
}

func TestDecideLoginLockoutGrows(t *testing.T) {
	r := DefaultRules().Login // 5 per 15 min, then 1, 2, 4, 8 min ... capped at 15
	var ev []time.Time
	for i := 0; i < 4; i++ {
		ev = append(ev, at(float64(i)))
	}
	if w := decide(r, ev, at(4)); w != 0 {
		t.Fatalf("4 failures must not lock, wait %v", w)
	}
	ev = append(ev, at(4)) // fifth failure
	if w := decide(r, ev, at(4)); w != time.Minute {
		t.Fatalf("fifth failure locks 1 min, got %v", w)
	}
	if w := decide(r, ev, at(4.5)); w != 30*time.Second {
		t.Fatalf("lock counts down, got %v", w)
	}
	if w := decide(r, ev, at(5.01)); w != 0 {
		t.Fatalf("lock over after the backoff, got %v", w)
	}
	ev = append(ev, at(5.01)) // sixth failure right after
	if w := decide(r, ev, at(5.01)); w != 2*time.Minute {
		t.Fatalf("sixth failure locks 2 min, got %v", w)
	}
	for i := 0; i < 10; i++ {
		ev = append(ev, at(7+float64(i)*0.1))
	}
	if w := decide(r, ev, at(8)); w > r.Window || w < 10*time.Minute {
		t.Fatalf("backoff must reach but not pass the window, got %v", w)
	}
	// Everything older than the window is forgotten.
	if w := decide(r, ev, at(8+16)); w != 0 {
		t.Fatalf("old failures must be forgotten, got %v", w)
	}
}

func TestDecideOTPWindow(t *testing.T) {
	r := DefaultRules().OTP // 3 per 10 minutes
	ev := []time.Time{at(0), at(1), at(2)}
	if w := decide(r, ev, at(2)); w != 8*time.Minute {
		t.Fatalf("fourth request waits until the first leaves the window, got %v", w)
	}
	if w := decide(r, ev, at(10)); w != 0 {
		t.Fatalf("free again after 10 minutes, got %v", w)
	}
	if w := decide(r, ev[:2], at(2)); w != 0 {
		t.Fatalf("two requests are fine, got %v", w)
	}
}

func TestLimiterWithMemoryStore(t *testing.T) {
	now := at(0)
	l := &Limiter{Store: &MemoryAttempts{}, Now: func() time.Time { return now }}
	r := DefaultRules().Pairing
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if err := l.Check(ctx, r, "ip-1"); err != nil {
			t.Fatalf("attempt %d refused: %v", i, err)
		}
		_ = l.Record(ctx, r, "ip-1")
	}
	err := l.Check(ctx, r, "ip-1")
	if err == nil {
		t.Fatal("sixth attempt must be refused")
	}
	if err := l.Check(ctx, r, "ip-2"); err != nil {
		t.Fatal("another address is not affected")
	}
	now = at(10.1)
	if err := l.Check(ctx, r, "ip-1"); err != nil {
		t.Fatalf("limit must lift after the window: %v", err)
	}
	_ = l.Record(ctx, r, "ip-1")
	_ = l.Reset(ctx, r, "ip-1")
	if ev, _ := l.Store.Since(ctx, r.Bucket, "ip-1", at(0)); len(ev) != 0 {
		t.Fatal("reset must forget the events")
	}
}

func TestSessionUsableRules(t *testing.T) {
	now := at(0)
	idle := 7 * 24 * time.Hour
	ok := sessionRow{LastSeenAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}
	if !sessionUsable(ok, now, idle) {
		t.Fatal("fresh session must work")
	}
	cases := map[string]sessionRow{
		"revoked":  {LastSeenAt: now, ExpiresAt: now.Add(time.Hour), Revoked: true},
		"disabled": {LastSeenAt: now, ExpiresAt: now.Add(time.Hour), Disabled: true},
		"absolute": {LastSeenAt: now, ExpiresAt: now},
		"idle":     {LastSeenAt: now.Add(-idle - time.Second), ExpiresAt: now.Add(time.Hour)},
	}
	for name, row := range cases {
		if sessionUsable(row, now, idle) {
			t.Errorf("%s session must not work", name)
		}
	}
	if !sessionUsable(sessionRow{LastSeenAt: now.Add(-idle), ExpiresAt: now.Add(time.Hour)}, now, idle) {
		t.Error("exactly at the idle limit still works")
	}
}

func TestReauthWindow(t *testing.T) {
	s := SessionInfo{ReauthAt: at(0)}
	if s.NeedsReauth(at(15), 15*time.Minute) {
		t.Fatal("15 minutes is still inside the window")
	}
	if !s.NeedsReauth(at(15.1), 15*time.Minute) {
		t.Fatal("after 15 minutes the password is needed again")
	}
}

func TestMockSenderLogsOnlyInLoudMode(t *testing.T) {
	var buf strings.Builder
	log := slogTo(&buf)
	c := Contact{ContactPhone, "+6281234567890"}
	_ = MockSender{Log: log}.Send(context.Background(), c, PurposeVerifyContact, "123456")
	out := buf.String()
	if !strings.Contains(out, "123456") || strings.Contains(out, "81234567890") || !strings.Contains(out, "0812****7890") {
		t.Fatalf("loud mock must log the code and a masked contact only: %s", out)
	}
	buf.Reset()
	_ = MockSender{Log: log, Quiet: true}.Send(context.Background(), c, PurposeVerifyContact, "123456")
	if strings.Contains(buf.String(), "123456") {
		t.Fatalf("quiet mock must not log the code: %s", buf.String())
	}
}

func TestNewCodeIsSixDigits(t *testing.T) {
	re := regexp.MustCompile(`^[0-9]{6}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		c := newCode()
		if !re.MatchString(c) {
			t.Fatalf("bad code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 40 {
		t.Fatal("codes are not random enough")
	}
}

func TestNewRejectsShortSecret(t *testing.T) {
	if _, err := New(nil, &CaptureSender{}, nil, Config{Secret: []byte("short")}); err == nil {
		t.Fatal("short secret accepted")
	}
}
