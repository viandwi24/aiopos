package auth

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// pairingService has no database: these tests touch only the code and hash helpers.
func pairingService(t *testing.T, secret string) *Service {
	t.Helper()
	return &Service{cfg: Config{Secret: []byte(secret)}.withDefaults()}
}

func TestPairingCodeShapeAndHash(t *testing.T) {
	s := pairingService(t, strings.Repeat("a", 32))
	six := regexp.MustCompile(`^[0-9]{6}$`)
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		code, hash := s.NewPairingCode()
		if !six.MatchString(code) {
			t.Fatalf("code %q is not six digits", code)
		}
		if hash != s.PairingCodeHash(code) || strings.Contains(hash, code) {
			t.Fatalf("hash must be stable and not hold the code: %q", hash)
		}
		seen[code] = true
	}
	if len(seen) < 150 {
		t.Errorf("only %d distinct codes in 200 draws", len(seen))
	}
}

func TestPairingHashDependsOnSecret(t *testing.T) {
	a := pairingService(t, strings.Repeat("a", 32)).PairingCodeHash("123456")
	b := pairingService(t, strings.Repeat("b", 32)).PairingCodeHash("123456")
	if a == b {
		t.Fatal("two secrets gave the same hash: a stolen table could be brute forced offline")
	}
}

func TestSixDigitsKeepsLeadingZeros(t *testing.T) {
	for n, want := range map[uint32]string{0: "000000", 7: "000007", 123456: "123456", 999999: "999999"} {
		if got := sixDigits(n); got != want {
			t.Errorf("sixDigits(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestValidPairingCode(t *testing.T) {
	for code, want := range map[string]bool{"123456": true, "000000": true, "12345": false, "1234567": false, "12345a": false, "": false, " 12345": false, "１２３４５６": false} {
		if got := validPairingCode(code); got != want {
			t.Errorf("validPairingCode(%q) = %v, want %v", code, got, want)
		}
	}
}

func TestPairingTTLDefault(t *testing.T) {
	if got := pairingService(t, strings.Repeat("a", 32)).PairingTTL(); got != 10*time.Minute {
		t.Fatalf("pairing code lives %v, want 10m", got)
	}
}

func TestPairingSubjectCountsAnIPv6PrefixOnce(t *testing.T) {
	s := pairingService(t, strings.Repeat("a", 32))
	same := [][2]string{
		{"2001:db8:1:2::1", "2001:db8:1:2:ffff:ffff:ffff:ffff"},
		{"2001:db8:1:2::1", "2001:0db8:0001:0002:0000:0000:0000:0002"},
	}
	for _, p := range same {
		if s.pairingSubject(p[0]) != s.pairingSubject(p[1]) {
			t.Errorf("%s and %s share a /64 and must share a count", p[0], p[1])
		}
	}
	apart := [][2]string{
		{"2001:db8:1:2::1", "2001:db8:1:3::1"},
		{"203.0.113.1", "203.0.113.2"}, // IPv4 stays per address
		{"203.0.113.1", "::ffff:203.0.113.2"},
	}
	for _, p := range apart {
		if s.pairingSubject(p[0]) == s.pairingSubject(p[1]) {
			t.Errorf("%s and %s are different callers", p[0], p[1])
		}
	}
	if s.pairingSubject("not-an-ip") == s.pairingSubject("203.0.113.1") {
		t.Error("an unparsable address must not collide with a real one")
	}
}
