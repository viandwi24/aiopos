package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// DeviceTokenPrefix tells device tokens apart from every other credential
// (auth-and-roles.md section 2): a leaked token is recognisable in a log scan.
const DeviceTokenPrefix = "pdv_"

// APIKeyPrefix tells public API keys apart from every other credential (docs/specs/public-api.md).
const APIKeyPrefix = "pak_"

// APIKeyShownLen is how many leading characters of a key are kept in clear to recognise it in a list.
const APIKeyShownLen = 12

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failing means the OS is broken; continuing would hand out guessable tokens.
		panic(fmt.Sprintf("auth: crypto/rand: %v", err))
	}
	return b
}

func newSessionToken() string { return base64.RawURLEncoding.EncodeToString(randomBytes(32)) }

func hashSessionToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// NewDeviceToken returns a fresh device token and the hash to store in devices.token_hash.
// The pairing flow calls it once; the token is shown to the device and never kept.
func NewDeviceToken() (token, hash string) {
	token = DeviceTokenPrefix + base64.RawURLEncoding.EncodeToString(randomBytes(32))
	return token, HashDeviceToken(token)
}

// HashDeviceToken is the hex SHA-256 stored in devices.token_hash. Tokens are 256 random bits, so a
// fast hash is enough: there is nothing to brute-force.
func HashDeviceToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// IsDeviceToken reports whether the credential has the device prefix.
func IsDeviceToken(token string) bool { return strings.HasPrefix(token, DeviceTokenPrefix) }

// CSRFToken derives the anti-CSRF token of a session. It is not stored: the server recomputes it.
// Cookies are sent by the browser on its own, a header is not, so requiring the header proves the
// request came from our page (auth-and-roles.md section 2).
func CSRFToken(secret []byte, sessionID uuid.UUID) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("csrf:"))
	m.Write(sessionID[:])
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// ValidCSRF compares in constant time.
func ValidCSRF(secret []byte, sessionID uuid.UUID, got string) bool {
	return hmac.Equal([]byte(CSRFToken(secret, sessionID)), []byte(got))
}

// subjectKey turns an account or address into the opaque key counters use, so the attempts table
// holds no phone numbers or emails.
func subjectKey(secret []byte, subject string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("subject:"))
	m.Write([]byte(subject))
	return hex.EncodeToString(m.Sum(nil))
}

func otpHash(secret []byte, challenge uuid.UUID, code string) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("otp:"))
	m.Write(challenge[:])
	m.Write([]byte(code))
	return m.Sum(nil)
}

// NewAPIKey returns a fresh public API key, the prefix to show in lists and the hash to store. The key
// is shown once and never kept.
func NewAPIKey() (key, prefix, hash string) {
	key = APIKeyPrefix + base64.RawURLEncoding.EncodeToString(randomBytes(32))
	return key, key[:APIKeyShownLen], HashAPIKey(key)
}

// HashAPIKey is the hex SHA-256 stored in api_keys.key_hash. Keys are 256 random bits, so a fast hash
// is enough, like device tokens.
func HashAPIKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// IsAPIKey reports whether the credential has the API key prefix.
func IsAPIKey(token string) bool { return strings.HasPrefix(token, APIKeyPrefix) }
