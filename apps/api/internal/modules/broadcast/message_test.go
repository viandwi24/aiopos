package broadcast

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/modules/broadcast/api"
)

func toSeg(s segmentJSON) api.Segment { return api.Segment(s) }

func TestWaPhone(t *testing.T) {
	for in, want := range map[string]string{
		"081234567890":        "6281234567890",
		"+62 812-3456-7890":   "6281234567890",
		"6281234567890":       "6281234567890",
		"81234567890":         "6281234567890",
		"":                    "",
		"12345":               "",
		"0812":                "",
		"0812345678901234567": "",
	} {
		if got := waPhone(in); got != want {
			t.Errorf("waPhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWaLinkEncodesLikeEncodeURIComponent(t *testing.T) {
	got := waLink("6281234567890", "Halo Budi & Ani!\nDiskon 10%")
	want := "https://wa.me/6281234567890?text=Halo%20Budi%20%26%20Ani%21%0ADiskon%2010%25"
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestFinalTextAlwaysCarriesTheFooter(t *testing.T) {
	got := finalText("Halo {nama}, ada promo di {usaha}", "Berhenti: {tautan_berhenti}", "Sari", "Kopi Kita", "https://x.test/promo/t")
	if !strings.HasPrefix(got, "Halo Sari, ada promo di Kopi Kita\n\n") || !strings.HasSuffix(got, "Berhenti: https://x.test/promo/t") {
		t.Fatalf("text = %q", got)
	}
	// A name that looks like a placeholder is not filled again.
	got = finalText("Halo {nama}", "Berhenti: {tautan_berhenti}", "{tautan_berhenti}", "Kopi", "https://x.test/u")
	if strings.Count(got, "https://x.test/u") != 1 {
		t.Fatalf("a placeholder inside a name was expanded: %q", got)
	}
}

func mustRing(t *testing.T, id, secret string, retired map[string][]byte) KeyRing {
	t.Helper()
	r, err := NewKeyRing(id, []byte(secret), retired)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTokenSignature(t *testing.T) {
	ring := mustRing(t, "k1", "0123456789abcdef0123456789abcdef", nil)
	b, c := uuid.New(), uuid.New()
	tok := ring.MakeToken(b, c)
	if gb, gc, cur, ok := ring.ParseToken(tok); !ok || !cur || gb != b || gc != c {
		t.Fatalf("valid token refused: %v %v %v %v", gb, gc, cur, ok)
	}
	other := uuid.New()
	foreign := mustRing(t, "k1", "another-secret-another-secret-12", nil)
	for name, bad := range map[string]string{
		"empty":        "",
		"wrong key":    foreign.MakeToken(b, c),
		"swapped biz":  strings.Replace(tok, b.String(), other.String(), 1),
		"swapped cust": strings.Replace(tok, c.String(), other.String(), 1),
		"truncated":    tok[:len(tok)-2],
		"three parts":  b.String() + "." + c.String() + ".00",
		"unknown kid":  strings.Replace(tok, "k1.", "k9.", 1),
		"not uuids":    "k1.a.b.c",
	} {
		if _, _, _, ok := ring.ParseToken(bad); ok {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, _, ok := (KeyRing{}).ParseToken(tok); ok {
		t.Error("no keys: accepted")
	}
}

func TestTokenRotation(t *testing.T) {
	b, c := uuid.New(), uuid.New()
	old := mustRing(t, "k1", "0123456789abcdef0123456789abcdef", nil)
	oldTok := old.MakeToken(b, c)
	rotated := mustRing(t, "k2", "fedcba9876543210fedcba9876543210", map[string][]byte{"k1": []byte("0123456789abcdef0123456789abcdef")})
	// A link sent before the rotation still verifies, but is marked retired (it may only stop).
	if gb, gc, cur, ok := rotated.ParseToken(oldTok); !ok || cur || gb != b || gc != c {
		t.Fatalf("old token after rotation: %v %v %v %v", gb, gc, cur, ok)
	}
	if _, _, cur, ok := rotated.ParseToken(rotated.MakeToken(b, c)); !ok || !cur {
		t.Fatal("new token refused or not current")
	}
	// Dropping the old key from the ring is the explicit revoke.
	dropped := mustRing(t, "k2", "fedcba9876543210fedcba9876543210", nil)
	if _, _, _, ok := dropped.ParseToken(oldTok); ok {
		t.Fatal("a dropped key still verifies")
	}
	if _, err := NewKeyRing("k2", []byte("short"), nil); err == nil {
		t.Fatal("short secret accepted")
	}
	if _, err := NewKeyRing("bad id", []byte("0123456789abcdef0123456789abcdef"), nil); err == nil {
		t.Fatal("bad key id accepted")
	}
	if _, err := NewKeyRing("k1", []byte("0123456789abcdef0123456789abcdef"), map[string][]byte{"k1": []byte("fedcba9876543210fedcba9876543210")}); err == nil {
		t.Fatal("duplicate key id accepted")
	}
}

func TestValidateSegment(t *testing.T) {
	d, big, spend, zero := 30, 4000, int64(100000), int64(0)
	ok := func(s segmentJSON) {
		t.Helper()
		if err := validateSegment(toSeg(s)); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	bad := func(s segmentJSON) {
		t.Helper()
		if err := validateSegment(toSeg(s)); err == nil {
			t.Errorf("%+v accepted", s)
		}
	}
	ok(segmentJSON{})
	ok(segmentJSON{VisitedWithinDays: &d, MinSpend: &spend, HasKasbon: true})
	bad(segmentJSON{VisitedWithinDays: &big})
	bad(segmentJSON{VisitedWithinDays: &d, NotVisitedWithinDays: &d})
	bad(segmentJSON{MinSpend: &zero})
}
