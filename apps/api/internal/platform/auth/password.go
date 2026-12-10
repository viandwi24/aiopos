package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// MaxPasswordBytes bounds the work an attacker can make us do with one request.
const MaxPasswordBytes = 256

// MinPasswordRunes is the shortest accepted password (docs: openapi RegisterRequest.password).
const MinPasswordRunes = 8

// ArgonParams are the argon2id cost settings. They live in the stored hash, so raising them later
// only affects new hashes; NeedsRehash tells Login when to upgrade an old one.
type ArgonParams struct {
	MemoryKiB uint32
	Time      uint32
	Threads   uint8
	KeyLen    uint32
	SaltLen   uint32
}

// DefaultArgon follows the OWASP minimum for argon2id (19 MiB, 2 passes, 1 lane), which keeps a
// login near 50 ms on the reference server. The 200 ms target in auth-and-roles.md is for PINs on
// tablets, not passwords here.
var DefaultArgon = ArgonParams{MemoryKiB: 19 * 1024, Time: 2, Threads: 1, KeyLen: 32, SaltLen: 16}

// PINArgon hashes staff PINs: argon2id like passwords, lighter so a tablet verifies one in about
// 200 ms (auth-and-roles.md section 2). The parameters sit inside each hash, so they can change
// later without breaking hashes already written.
var PINArgon = ArgonParams{MemoryKiB: 8 * 1024, Time: 2, Threads: 1, KeyLen: 32, SaltLen: 16}

// TestArgon is for unit tests only: fast and weak.
var TestArgon = ArgonParams{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

var errBadHash = errors.New("auth: malformed password hash")

// HashPassword returns a PHC string: $argon2id$v=19$m=...,t=...,p=...$salt$hash.
func HashPassword(p ArgonParams, password string) (string, error) {
	salt := make([]byte, p.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, p.Time, p.MemoryKiB, p.Threads, p.KeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.MemoryKiB, p.Time, p.Threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword compares in constant time. A malformed hash is an error, a wrong password is not.
func VerifyPassword(encoded, password string) (ok bool, params ArgonParams, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, params, errBadHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, params, errBadHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.MemoryKiB, &params.Time, &params.Threads); err != nil {
		return false, params, errBadHash
	}
	// A hostile or corrupt row must not make us allocate gigabytes.
	if params.MemoryKiB == 0 || params.MemoryKiB > 1<<20 || params.Time == 0 || params.Time > 16 || params.Threads == 0 {
		return false, params, errBadHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false, params, errBadHash
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false, params, errBadHash
	}
	params.SaltLen, params.KeyLen = uint32(len(salt)), uint32(len(want))
	got := argon2.IDKey([]byte(password), salt, params.Time, params.MemoryKiB, params.Threads, params.KeyLen)
	return subtle.ConstantTimeCompare(got, want) == 1, params, nil
}

// NeedsRehash reports whether the stored hash is weaker than the current settings.
func NeedsRehash(stored, current ArgonParams) bool {
	return stored.MemoryKiB < current.MemoryKiB || stored.Time < current.Time
}
