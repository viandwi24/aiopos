package provider

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// MockCode is the provider code of the simulator (BROADCAST_PROVIDER=mock).
const MockCode = "mock"

// MockSignatureHeader carries "t=<unix seconds>,v1=<hex HMAC-SHA256>" over "<t>.<raw body>" with
// BROADCAST_MOCK_WEBHOOK_SECRET. The format is ours, made up for the simulator like the QRIS mock of
// core/payments; it describes no real partner.
const MockSignatureHeader = "X-Mock-Signature"

// MockTolerance is how far a signed timestamp may be from now; an old notification replayed later is refused.
const MockTolerance = 5 * time.Minute

// MockNotification is the body of a mock webhook.
type MockNotification struct {
	EventID     string    `json:"event_id"`
	Type        string    `json:"type"`
	ProviderRef string    `json:"provider_ref"`
	ErrorCode   string    `json:"error_code,omitempty"`
	OccurredAt  time.Time `json:"occurred_at"`
}

// Mock is the sandbox provider: Send records nothing outside the database and returns a made-up reference.
type Mock struct {
	Secret []byte
	Now    func() time.Time
}

func (m Mock) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Code implements Provider.
func (Mock) Code() string { return MockCode }

// Send implements Provider.
func (Mock) Send(_ context.Context, _ Message) (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "mock-" + hex.EncodeToString(b[:]), nil
}

// Sign returns the header value for body at time t.
func (m Mock) Sign(body []byte, t time.Time) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	return "t=" + ts + ",v1=" + m.mac(ts, body)
}

func (m Mock) mac(ts string, body []byte) string {
	h := hmac.New(sha256.New, m.Secret)
	h.Write([]byte(ts))
	h.Write([]byte("."))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// ParseWebhook implements Provider.
func (m Mock) ParseWebhook(h http.Header, body []byte) (Event, error) {
	if len(m.Secret) == 0 {
		return Event{}, fmt.Errorf("%w: no secret configured", ErrSignature)
	}
	var ts, sig string
	for _, part := range strings.Split(h.Get(MockSignatureHeader), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sig = v
		}
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return Event{}, fmt.Errorf("%w: missing or malformed header", ErrSignature)
	}
	if !hmac.Equal([]byte(sig), []byte(m.mac(ts, body))) {
		return Event{}, fmt.Errorf("%w: mismatch", ErrSignature)
	}
	if d := m.now().Sub(time.Unix(sec, 0)); d > MockTolerance || d < -MockTolerance {
		return Event{}, fmt.Errorf("%w: timestamp outside %s", ErrSignature, MockTolerance)
	}
	var n MockNotification
	if err := json.Unmarshal(body, &n); err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	switch n.Type {
	case EventDelivered, EventRead, EventFailed, EventStop:
	default:
		return Event{}, fmt.Errorf("%w: type", ErrMalformed)
	}
	if n.EventID == "" || len(n.EventID) > 100 || n.ProviderRef == "" || len(n.ProviderRef) > 200 || len(n.ErrorCode) > 100 {
		return Event{}, fmt.Errorf("%w: event_id and provider_ref are required", ErrMalformed)
	}
	at := n.OccurredAt
	if at.IsZero() {
		at = m.now()
	}
	return Event{EventID: n.EventID, Type: n.Type, ProviderRef: n.ProviderRef, ErrorCode: n.ErrorCode, OccurredAt: at}, nil
}
