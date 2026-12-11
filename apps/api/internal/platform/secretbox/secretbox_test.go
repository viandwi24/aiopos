package secretbox

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func key(b byte) []byte { return bytes.Repeat([]byte{b}, KeySize) }

func TestRoundTrip(t *testing.T) {
	box, err := New("k1", Key{ID: "k1", Bytes: key(1)})
	if err != nil {
		t.Fatal(err)
	}
	id, ct, err := box.Seal([]byte("lbp_live_secret"), "ctx")
	if err != nil || id != "k1" {
		t.Fatalf("seal: %v %q", err, id)
	}
	if bytes.Contains(ct, []byte("lbp_live")) {
		t.Fatal("ciphertext leaks plaintext")
	}
	got, err := box.Open(id, ct, "ctx")
	if err != nil || string(got) != "lbp_live_secret" {
		t.Fatalf("open: %v %q", err, got)
	}
	_, ct2, _ := box.Seal([]byte("lbp_live_secret"), "ctx")
	if bytes.Equal(ct, ct2) {
		t.Fatal("nonce reused: two seals are identical")
	}
}

func TestWrongKeyAndTamper(t *testing.T) {
	a, _ := New("k1", Key{ID: "k1", Bytes: key(1)})
	b, _ := New("k1", Key{ID: "k1", Bytes: key(2)})
	id, ct, _ := a.Seal([]byte("x"), "c")
	if _, err := b.Open(id, ct, "c"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong key: %v", err)
	}
	ct[len(ct)-1] ^= 1
	if _, err := a.Open(id, ct, "c"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("tampered: %v", err)
	}
	if _, err := a.Open("k1", []byte("short"), "c"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("short: %v", err)
	}
	if _, err := a.Open("nope", ct, "c"); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown id: %v", err)
	}
}

func TestRotation(t *testing.T) {
	old, _ := New("k1", Key{ID: "k1", Bytes: key(1)})
	id, ct, _ := old.Seal([]byte("secret"), "c")
	rotated, err := New("k2", Key{ID: "k1", Bytes: key(1)}, Key{ID: "k2", Bytes: key(2)})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rotated.Open(id, ct, "c"); err != nil || string(got) != "secret" {
		t.Fatalf("old value under rotated box: %v", err)
	}
	nid, _, _ := rotated.Seal([]byte("secret"), "c")
	if nid != "k2" {
		t.Fatalf("new values must use the active key, got %q", nid)
	}
	// The key id is authenticated: relabelling a k1 ciphertext as k2 fails.
	if _, err := rotated.Open("k2", ct, "c"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("relabelled: %v", err)
	}
}

func TestValidationAndNoKey(t *testing.T) {
	if _, err := New("k1", Key{ID: "k1", Bytes: []byte("short")}); err == nil {
		t.Fatal("short key accepted")
	}
	if _, err := New("zz", Key{ID: "k1", Bytes: key(1)}); err == nil {
		t.Fatal("active key outside the set accepted")
	}
	var none *Box
	if none.Enabled() {
		t.Fatal("nil box enabled")
	}
	if _, _, err := none.Seal([]byte("x"), "c"); !errors.Is(err, ErrNoKey) {
		t.Fatal("seal without key")
	}
	k, err := ParseKey("k1", base64.StdEncoding.EncodeToString(key(3)))
	if err != nil || len(k.Bytes) != KeySize {
		t.Fatalf("parse: %v", err)
	}
	if _, err := ParseKey("k1", "not base64!"); err == nil || strings.Contains(err.Error(), "not base64") {
		t.Fatalf("parse error must not echo input: %v", err)
	}
}

func TestOpenBindsTheContext(t *testing.T) {
	box, err := New("k1", Key{ID: "k1", Bytes: key(1)})
	if err != nil {
		t.Fatal(err)
	}
	id, ct, err := box.Seal([]byte("lbp_live_secret"), "biz-a|acct-1|api_key")
	if err != nil {
		t.Fatal(err)
	}
	for _, ctx := range []string{"biz-b|acct-1|api_key", "biz-a|acct-2|api_key", "biz-a|acct-1|webhook_secret", ""} {
		if _, err := box.Open(id, ct, ctx); !errors.Is(err, ErrDecrypt) {
			t.Fatalf("a ciphertext opened under context %q: %v", ctx, err)
		}
	}
	if got, err := box.Open(id, ct, "biz-a|acct-1|api_key"); err != nil || string(got) != "lbp_live_secret" {
		t.Fatalf("own context: %v", err)
	}
}
