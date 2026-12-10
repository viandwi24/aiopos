package integrations

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// Header names of a webhook request (docs/specs/public-api.md).
const (
	HeaderEvent     = "X-POS-Event"
	HeaderDelivery  = "X-POS-Delivery"
	HeaderTimestamp = "X-POS-Timestamp"
	HeaderSignature = "X-POS-Signature"
	// ReplayWindow is how far a timestamp may be from the receiver's clock.
	ReplayWindow = 5 * time.Minute
)

// Sign returns the value of X-POS-Signature: "v1=" and the hex HMAC-SHA256 of "<timestamp>.<body>" under
// the endpoint secret.
func Sign(secret string, timestamp int64, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(timestamp, 10)))
	m.Write([]byte("."))
	m.Write(body)
	return "v1=" + hex.EncodeToString(m.Sum(nil))
}

// Verify is what a receiver does: the timestamp must be within ReplayWindow of now and the signature must
// match in constant time. It is exported for tests and as the reference of docs/integrations/public-api.md.
func Verify(secret, signatureHeader, timestampHeader string, body []byte, now time.Time) bool {
	ts, err := strconv.ParseInt(strings.TrimSpace(timestampHeader), 10, 64)
	if err != nil {
		return false
	}
	d := now.Sub(time.Unix(ts, 0))
	if d < 0 {
		d = -d
	}
	if d > ReplayWindow {
		return false
	}
	want := Sign(secret, ts, body)
	return hmac.Equal([]byte(want), []byte(strings.TrimSpace(signatureHeader)))
}
