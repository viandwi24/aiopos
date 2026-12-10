package integrations

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/integrations/api"
	"pos/api/internal/platform/tenant"
)

func newTestService(t *testing.T, allowLocal bool) *Service {
	t.Helper()
	s, err := New(tenant.New(nil), Options{SecretKey: []byte("test-secret-key-test-secret-key!"), AllowLocal: allowLocal})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "127.1.2.3", "10.0.0.1", "172.16.5.5", "172.31.255.255", "192.168.1.1", "169.254.169.254", "169.254.0.1",
		"100.64.0.1", "100.100.100.200", "0.0.0.0", "0.1.2.3", "224.0.0.1", "240.0.0.1", "255.255.255.255", "192.0.2.5", "198.18.0.1",
		"::1", "::", "fe80::1", "fc00::1", "fd00:ec2::254", "ff02::1", "::ffff:10.0.0.1", "::ffff:127.0.0.1", "::ffff:169.254.169.254", "64:ff9b::1", "2001:db8::1",
		"64:ff9b::a00:1", "64:ff9b:1::1", "2002:a00:1::1", "2002:7f00:1::", "2001:0:4136:e378:8000:63bf:3fff:fdd2", "::10.0.0.1", "::7f00:1",
	}
	for _, s := range blocked {
		if !blockedIP(netip.MustParseAddr(s), false) {
			t.Errorf("%s should be blocked", s)
		}
	}
	allowed := []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "172.32.0.1", "2606:4700:4700::1111", "::ffff:8.8.8.8", "2a00:1450:4001::1"}
	for _, s := range allowed {
		if blockedIP(netip.MustParseAddr(s), false) {
			t.Errorf("%s should be allowed", s)
		}
	}
	if blockedIP(netip.MustParseAddr("127.0.0.1"), true) || blockedIP(netip.MustParseAddr("::1"), true) {
		t.Error("loopback must pass in development")
	}
	if !blockedIP(netip.MustParseAddr("169.254.169.254"), true) || !blockedIP(netip.MustParseAddr("10.0.0.1"), true) {
		t.Error("development mode must not open private or metadata addresses")
	}
}

func TestValidateURL(t *testing.T) {
	prod, dev := newTestService(t, false), newTestService(t, true)
	ok := []string{"https://example.com/hook", "https://hooks.toko.co.id:8443/x?y=1", "https://8.8.8.8/hook"}
	for _, u := range ok {
		if err := prod.validateURL(u); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
	bad := []string{
		"http://example.com/hook", "ftp://example.com/x", "example.com/hook", "https://", "https://user:pass@example.com/x",
		"https://localhost/x", "https://127.0.0.1/x", "https://10.1.2.3/x", "https://169.254.169.254/latest", "https://[::1]/x", "https://[fe80::1]/x",
		"https://intranet/x", "https://db.internal/x", "https://printer.local/x", "http://localhost:8080/x", "https://" + strings.Repeat("a", 600) + ".com", "x",
	}
	for _, u := range bad {
		err := prod.validateURL(u)
		var ae interface{ Code() string }
		if err == nil || !errors.As(err, &ae) || ae.Code() != "webhook_url_invalid" {
			t.Errorf("%s accepted or wrong error: %v", u, err)
		}
	}
	for _, u := range []string{"http://localhost:8080/x", "http://127.0.0.1:9/x", "https://localhost/x"} {
		if err := dev.validateURL(u); err != nil {
			t.Errorf("dev: %s refused: %v", u, err)
		}
	}
	for _, u := range []string{"http://example.com/x", "http://10.0.0.1/x", "https://169.254.169.254/x"} {
		if dev.validateURL(u) == nil {
			t.Errorf("dev: %s accepted", u)
		}
	}
}

// The dialer refuses the address the connection really goes to, whatever name was written in the URL.
func TestGuardedClientRefusesLoopbackAndDoesNotFollowRedirects(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/redir" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	_, err := newGuardedClient(false).Get(srv.URL) // 127.0.0.1
	if !errors.Is(err, errBlockedAddress) {
		t.Fatalf("loopback reached: %v", err)
	}
	_, err = newGuardedClient(false).Get(strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)) // a name that resolves to loopback
	if !errors.Is(err, errBlockedAddress) {
		t.Fatalf("localhost reached: %v", err)
	}
	if hits != 0 {
		t.Fatalf("server was reached %d times", hits)
	}
	resp, err := newGuardedClient(true).Get(srv.URL + "/redir")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || hits != 1 {
		t.Fatalf("redirect followed: status %d, hits %d", resp.StatusCode, hits)
	}
}

func TestSignAndVerify(t *testing.T) {
	secret, body := "whsec_test", []byte(`{"id":"x"}`)
	now := time.Unix(1_800_000_000, 0)
	sig := Sign(secret, now.Unix(), body)
	if !strings.HasPrefix(sig, "v1=") || len(sig) != 3+64 {
		t.Fatalf("signature shape: %s", sig)
	}
	ts := "1800000000"
	if !Verify(secret, sig, ts, body, now) || !Verify(secret, sig, ts, body, now.Add(4*time.Minute)) || !Verify(secret, sig, ts, body, now.Add(-4*time.Minute)) {
		t.Fatal("a good signature was refused")
	}
	if Verify(secret, sig, ts, body, now.Add(6*time.Minute)) || Verify(secret, sig, ts, body, now.Add(-6*time.Minute)) {
		t.Fatal("a replay outside the window was accepted")
	}
	if Verify(secret, sig, ts, []byte(`{"id":"y"}`), now) || Verify("whsec_other", sig, ts, body, now) || Verify(secret, sig, "1800000001", body, now) || Verify(secret, "v1=00", ts, body, now) || Verify(secret, sig, "abc", body, now) {
		t.Fatal("a wrong body, secret, timestamp or signature was accepted")
	}
}

func TestBackoff(t *testing.T) {
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute}
	for i, w := range want {
		if got := Backoff(i + 1); got != w {
			t.Errorf("Backoff(%d) = %s, want %s", i+1, got, w)
		}
	}
	if Backoff(40) != maxBackoff {
		t.Errorf("Backoff is not capped: %s", Backoff(40))
	}
}

func TestSecretSealing(t *testing.T) {
	s := newTestService(t, false)
	id := uuid.New()
	enc, err := s.seal(id, "whsec_abcdefghijkl")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), "whsec_") || strings.Contains(string(enc), "abcdefghijkl") {
		t.Fatal("the secret is in clear text")
	}
	if got, err := s.open(id, enc); err != nil || got != "whsec_abcdefghijkl" {
		t.Fatalf("open: %q %v", got, err)
	}
	if _, err := s.open(uuid.New(), enc); err == nil {
		t.Fatal("a secret opened under another endpoint id")
	}
	other, _ := New(tenant.New(nil), Options{SecretKey: []byte("another-secret-key-another-key!!")})
	if _, err := other.open(id, enc); err == nil {
		t.Fatal("a secret opened with another key")
	}
	if secretHint("whsec_abcdefghijkl") != "ijkl" {
		t.Fatal("hint")
	}
}

func TestKeyLimiter(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := newKeyLimiter(func() time.Time { return now })
	id := uuid.New()
	for i := 1; i <= 10; i++ {
		rem, _, ok := l.allow(id, 10)
		if !ok || rem != 10-i {
			t.Fatalf("request %d: remaining %d ok %v", i, rem, ok)
		}
	}
	if _, retry, ok := l.allow(id, 10); ok || retry < 1 || retry > 60 {
		t.Fatalf("11th request: ok %v retry %d", ok, retry)
	}
	if _, _, ok := l.allow(uuid.New(), 10); !ok {
		t.Fatal("another key shares the window")
	}
	now = now.Add(61 * time.Second)
	if _, _, ok := l.allow(id, 10); !ok {
		t.Fatal("the window did not reset")
	}
}

func TestScopesAndEvents(t *testing.T) {
	for _, o := range api.Scopes {
		if !api.ValidScope(o.Key) || o.Label == "" {
			t.Errorf("scope %v", o)
		}
	}
	if api.ValidScope("stock.adjust") || api.ValidScope("") || api.ValidEvent("payment.captured") || !api.ValidEvent("order.paid") {
		t.Error("the scope or event catalog changed shape")
	}
	if _, err := cleanScopes(nil); err == nil {
		t.Error("no scope accepted")
	}
	if got, err := cleanScopes([]string{"orders.read", "catalog.read", "orders.read"}); err != nil || len(got) != 2 || got[0] != "catalog.read" {
		t.Errorf("cleanScopes: %v %v", got, err)
	}
	if _, err := cleanEvents([]string{"order.paid", "nope"}); err == nil {
		t.Error("unknown event accepted")
	}
}

func TestSecretSealingKeyRing(t *testing.T) {
	id := uuid.New()
	oldKey := []byte("old-webhook-key-old-webhook-key!")
	oldSvc, err := New(tenant.New(nil), Options{SecretKey: oldKey, SecretKeyID: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	enc, err := oldSvc.seal(id, "whsec_oldsecretvalue")
	if err != nil {
		t.Fatal(err)
	}
	// Rotated: a new key under a new id, the old pair kept so the old secrets still open.
	rotated, err := New(tenant.New(nil), Options{SecretKey: []byte("new-webhook-key-new-webhook-key!"), SecretKeyID: "k2", OldKeys: map[string][]byte{"k1": oldKey}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rotated.open(id, enc); err != nil || got != "whsec_oldsecretvalue" {
		t.Fatalf("old key no longer opens: %q %v", got, err)
	}
	fresh, err := rotated.seal(id, "whsec_newsecretvalue")
	if err != nil || string(fresh[2:4]) != "k2" {
		t.Fatalf("new secrets are sealed with the current key: %q %v", fresh, err)
	}
	// Dropping the old pair revokes what it sealed.
	dropped, _ := New(tenant.New(nil), Options{SecretKey: []byte("new-webhook-key-new-webhook-key!"), SecretKeyID: "k2"})
	if _, err := dropped.open(id, enc); err == nil {
		t.Fatal("a secret sealed with a dropped key opened")
	}
	if _, err := dropped.open(id, fresh); err != nil {
		t.Fatal(err)
	}
	// An old key may not reuse the id of the current one.
	if _, err := New(tenant.New(nil), Options{SecretKey: oldKey, SecretKeyID: "k1", OldKeys: map[string][]byte{"k1": oldKey}}); err == nil {
		t.Fatal("duplicate key id accepted")
	}
	// No key: API keys still work, webhook secrets cannot be made.
	none, err := New(tenant.New(nil), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := none.seal(id, "x"); !errors.Is(err, api.ErrWebhooksNotConfigured) {
		t.Fatalf("unconfigured: %v", err)
	}
	if _, err := none.open(id, enc); err == nil {
		t.Fatal("opened without a key")
	}
	if _, err := none.open(id, []byte{1}); err == nil {
		t.Fatal("short input opened")
	}
}

func TestMissLimiter(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := newMissLimiter(func() time.Time { return now })
	for i := 0; i < MaxUnknownKeysPerMinute; i++ {
		if _, b := l.blocked("1.2.3.4"); b {
			t.Fatalf("blocked after %d misses", i)
		}
		l.miss("1.2.3.4")
	}
	wait, b := l.blocked("1.2.3.4")
	if !b || wait < 1 || wait > 60 {
		t.Fatalf("not blocked: %d %v", wait, b)
	}
	if _, b := l.blocked("5.6.7.8"); b {
		t.Fatal("another address was blocked")
	}
	if _, b := l.blocked(""); b {
		t.Fatal("an unknown address is never blocked")
	}
	now = now.Add(61 * time.Second)
	if _, b := l.blocked("1.2.3.4"); b {
		t.Fatal("still blocked after the window")
	}
}
