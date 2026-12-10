package broadcast

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// The public consent link of one customer: "<key id>.<business id>.<customer id>.<hex HMAC-SHA256>". The keys are
// the module's own secrets (BROADCAST_TOKEN_SECRET and the retired ones), not SESSION_SECRET: rotating the session
// secret leaves every link alone, and a retired key id keeps working for stopping (review wave 8, M4). Nothing is
// stored. An unsubscribe link must keep working, so there is no expiry.
const tokenLabel = "broadcast-consent-link"

// MinKeyBytes is the shortest accepted link secret.
const MinKeyBytes = 32

var keyIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,16}$`)

// KeyRing is the set of link keys: Current signs new links; Retired still verify old ones, but only for stopping
// (opt_out) and for showing the page, never for agreeing, so a leaked old key cannot create consent.
type KeyRing struct {
	CurrentID string
	Keys      map[string][]byte // key id -> secret, Current included
}

// NewKeyRing checks and builds a ring. retired maps key id -> secret.
func NewKeyRing(currentID string, current []byte, retired map[string][]byte) (KeyRing, error) {
	if !keyIDPattern.MatchString(currentID) {
		return KeyRing{}, errors.New("link key id must be 1 to 16 of A-Z a-z 0-9 _ -")
	}
	if len(current) < MinKeyBytes {
		return KeyRing{}, fmt.Errorf("link secret must be at least %d bytes", MinKeyBytes)
	}
	r := KeyRing{CurrentID: currentID, Keys: map[string][]byte{currentID: current}}
	for id, secret := range retired {
		if !keyIDPattern.MatchString(id) {
			return KeyRing{}, fmt.Errorf("retired link key id %q is not valid", id)
		}
		if _, dup := r.Keys[id]; dup {
			return KeyRing{}, fmt.Errorf("link key id %q is used twice", id)
		}
		if len(secret) < MinKeyBytes {
			return KeyRing{}, fmt.Errorf("retired link secret %q must be at least %d bytes", id, MinKeyBytes)
		}
		r.Keys[id] = secret
	}
	return r, nil
}

func tokenKey(secret []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(tokenLabel))
	return h.Sum(nil)
}

func tokenMAC(secret []byte, kid string, businessID, customerID uuid.UUID) string {
	h := hmac.New(sha256.New, tokenKey(secret))
	h.Write([]byte(kid + "." + businessID.String() + "." + customerID.String()))
	return hex.EncodeToString(h.Sum(nil))
}

// MakeToken signs a customer's link token with the current key.
func (r KeyRing) MakeToken(businessID, customerID uuid.UUID) string {
	return r.CurrentID + "." + businessID.String() + "." + customerID.String() + "." +
		tokenMAC(r.Keys[r.CurrentID], r.CurrentID, businessID, customerID)
}

// ParseToken verifies a link token and returns the ids inside; ok is false for anything not signed by a key of the
// ring. current says whether the token was signed by the current key (a retired one may only stop).
func (r KeyRing) ParseToken(token string) (businessID, customerID uuid.UUID, current, ok bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 4 {
		return uuid.Nil, uuid.Nil, false, false
	}
	secret, known := r.Keys[parts[0]]
	if !known || len(secret) == 0 {
		return uuid.Nil, uuid.Nil, false, false
	}
	b, err1 := uuid.Parse(parts[1])
	c, err2 := uuid.Parse(parts[2])
	if err1 != nil || err2 != nil {
		return uuid.Nil, uuid.Nil, false, false
	}
	if !hmac.Equal([]byte(parts[3]), []byte(tokenMAC(secret, parts[0], b, c))) {
		return uuid.Nil, uuid.Nil, false, false
	}
	return b, c, parts[0] == r.CurrentID, true
}
