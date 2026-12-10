package accounting

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// sealedVersion starts every sealed key: version, key id length, key id, nonce, ciphertext (the layout of the
// webhook secrets of core/integrations, with a key of its own: ACCOUNTING_SYNC_SECRET).
const sealedVersion byte = 1

var errKeyUnreadable = errors.New("accounting: connection key cannot be decrypted")

// sealer encrypts the provider keys of the connections at rest. The business id is bound as additional data, so
// a ciphertext cannot be copied to another business.
type sealer struct {
	id   string
	aead cipher.AEAD
}

func newSealer(id string, secret []byte) (*sealer, error) {
	if len(secret) == 0 {
		return nil, nil
	}
	if id == "" || len(id) > 32 {
		return nil, errors.New("accounting: sync key id must be 1 to 32 characters")
	}
	sum := sha256.Sum256(secret)
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, fmt.Errorf("accounting: sync cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("accounting: sync cipher: %w", err)
	}
	return &sealer{id: id, aead: aead}, nil
}

func (z *sealer) seal(businessID uuid.UUID, plain string) ([]byte, error) {
	nonce := make([]byte, z.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("accounting: random nonce: %w", err)
	}
	out := append([]byte{sealedVersion, byte(len(z.id))}, z.id...)
	out = append(out, nonce...)
	return z.aead.Seal(out, nonce, []byte(plain), businessID[:]), nil
}

func (z *sealer) open(businessID uuid.UUID, enc []byte) (string, error) {
	if len(enc) < 2 || enc[0] != sealedVersion || len(enc) < 2+int(enc[1]) {
		return "", errKeyUnreadable
	}
	if string(enc[2:2+int(enc[1])]) != z.id {
		return "", errKeyUnreadable
	}
	rest := enc[2+int(enc[1]):]
	n := z.aead.NonceSize()
	if len(rest) <= n {
		return "", errKeyUnreadable
	}
	plain, err := z.aead.Open(nil, rest[:n], rest[n:], businessID[:])
	if err != nil {
		return "", errKeyUnreadable
	}
	return string(plain), nil
}

func keyHint(key string) string {
	if len(key) <= 4 {
		return ""
	}
	return key[len(key)-4:]
}
