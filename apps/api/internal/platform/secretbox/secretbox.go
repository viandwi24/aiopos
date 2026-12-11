// Package secretbox encrypts small secrets that must be stored in the database and read back by the server
// (a business's own payment gateway keys, ADR-0023). AES-256-GCM, a fresh random nonce per value, and a key
// id stored next to the ciphertext so the master key can rotate: the box holds the active key plus older keys
// that can still decrypt.
//
// The plaintext is never logged and never part of an error. The ciphertext layout is nonce || sealed.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
)

// KeySize is the master key length in bytes (AES-256).
const KeySize = 32

var (
	// ErrUnknownKey: the ciphertext names a key id this box does not hold (a key that was dropped).
	ErrUnknownKey = errors.New("secretbox: unknown key id")
	// ErrDecrypt: the ciphertext is damaged or was sealed under another key. No detail on purpose.
	ErrDecrypt = errors.New("secretbox: cannot decrypt")
	// ErrNoKey: the box has no active key (the feature is off in this process).
	ErrNoKey = errors.New("secretbox: no master key configured")
)

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// Key is one master key with its id.
type Key struct {
	ID    string
	Bytes []byte
}

// Box seals with the active key and opens with any key it holds. The zero Box (and a nil *Box) has no key.
type Box struct {
	active string
	keys   map[string]cipher.AEAD
}

// New returns a box. active names the key used to seal; it must be one of keys. Every key is KeySize bytes.
func New(active string, keys ...Key) (*Box, error) {
	b := &Box{active: active, keys: map[string]cipher.AEAD{}}
	for _, k := range keys {
		if !idPattern.MatchString(k.ID) {
			return nil, fmt.Errorf("secretbox: key id %q must be 1 to 32 letters, digits, - or _", k.ID)
		}
		if len(k.Bytes) != KeySize {
			return nil, fmt.Errorf("secretbox: key %q must be %d bytes", k.ID, KeySize)
		}
		if _, dup := b.keys[k.ID]; dup {
			return nil, fmt.Errorf("secretbox: duplicate key id %q", k.ID)
		}
		blk, err := aes.NewCipher(k.Bytes)
		if err != nil {
			return nil, fmt.Errorf("secretbox: key %q: %w", k.ID, err)
		}
		gcm, err := cipher.NewGCM(blk)
		if err != nil {
			return nil, fmt.Errorf("secretbox: key %q: %w", k.ID, err)
		}
		b.keys[k.ID] = gcm
	}
	if _, ok := b.keys[active]; !ok {
		return nil, fmt.Errorf("secretbox: active key %q is not among the keys", active)
	}
	return b, nil
}

// ParseKey decodes a master key given as base64 (standard or URL alphabet, padded or not) of KeySize bytes.
func ParseKey(id, encoded string) (Key, error) {
	var raw []byte
	var err error
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if raw, err = enc.DecodeString(encoded); err == nil {
			break
		}
	}
	if err != nil || len(raw) != KeySize {
		return Key{}, fmt.Errorf("secretbox: master key must be base64 of %d bytes", KeySize)
	}
	return Key{ID: id, Bytes: raw}, nil
}

// Enabled reports whether the box can seal.
func (b *Box) Enabled() bool { return b != nil && b.active != "" }

// ActiveID is the id new values are sealed under.
func (b *Box) ActiveID() string {
	if b == nil {
		return ""
	}
	return b.active
}

// Seal encrypts plaintext under the active key and returns the key id with the ciphertext.
//
// context names what the value belongs to (for example business id, account id and the column, joined with "|"):
// it is authenticated with the data but not stored, so a ciphertext copied to another row or column fails to open.
func (b *Box) Seal(plaintext []byte, context string) (keyID string, ciphertext []byte, err error) {
	if !b.Enabled() {
		return "", nil, ErrNoKey
	}
	gcm := b.keys[b.active]
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", nil, fmt.Errorf("secretbox: nonce: %w", err)
	}
	return b.active, gcm.Seal(nonce, nonce, plaintext, aad(b.active, context)), nil
}

// Open decrypts a ciphertext sealed under keyID. The key id is bound into the sealed data, so a ciphertext
// cannot be passed off under another id.
func (b *Box) Open(keyID string, ciphertext []byte, context string) ([]byte, error) {
	if b == nil || len(b.keys) == 0 {
		return nil, ErrNoKey
	}
	gcm, ok := b.keys[keyID]
	if !ok {
		return nil, ErrUnknownKey
	}
	if len(ciphertext) < gcm.NonceSize()+gcm.Overhead() {
		return nil, ErrDecrypt
	}
	nonce, sealed := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	out, err := gcm.Open(nil, nonce, sealed, aad(keyID, context))
	if err != nil {
		return nil, ErrDecrypt
	}
	return out, nil
}

// aad is what is authenticated besides the ciphertext: the key id and the context the caller named.
func aad(keyID, context string) []byte { return []byte(keyID + "|" + context) }
