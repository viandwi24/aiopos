package integrations

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"pos/api/internal/core/integrations/api"
)

// SecretPrefix starts every webhook signing secret.
const SecretPrefix = "whsec_"

func newWebhookSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("integrations: random secret: %w", err)
	}
	return SecretPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// sealedVersion starts every sealed secret: version, key id length, key id, nonce, ciphertext.
const sealedVersion byte = 1

// seal encrypts the secret of endpoint id with the current key; the id is bound as additional data so a
// ciphertext cannot be copied to another endpoint, and the key id travels with it so old keys keep working.
func (s *Service) seal(id uuid.UUID, secret string) ([]byte, error) {
	aead := s.aeads[s.opt.SecretKeyID]
	if aead == nil || len(s.opt.SecretKey) == 0 {
		return nil, api.ErrWebhooksNotConfigured
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("integrations: random nonce: %w", err)
	}
	kid := s.opt.SecretKeyID
	out := append([]byte{sealedVersion, byte(len(kid))}, kid...)
	out = append(out, nonce...)
	return aead.Seal(out, nonce, []byte(secret), id[:]), nil
}

var errSecretUnreadable = errors.New("integrations: secret cannot be decrypted")

func (s *Service) open(id uuid.UUID, enc []byte) (string, error) {
	if len(enc) < 2 || enc[0] != sealedVersion || len(enc) < 2+int(enc[1]) {
		return "", errSecretUnreadable
	}
	kid := string(enc[2 : 2+int(enc[1])])
	aead := s.aeads[kid]
	if aead == nil {
		return "", errSecretUnreadable
	}
	rest := enc[2+int(enc[1]):]
	n := aead.NonceSize()
	if len(rest) <= n {
		return "", errSecretUnreadable
	}
	plain, err := aead.Open(nil, rest[:n], rest[n:], id[:])
	if err != nil {
		return "", errSecretUnreadable
	}
	return string(plain), nil
}

func secretHint(secret string) string {
	if len(secret) <= 4 {
		return secret
	}
	return secret[len(secret)-4:]
}
