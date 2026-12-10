package provider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// MockCode is the provider code of the sandbox simulator (BILLING_PROVIDER=mock).
const MockCode = "mock"

// MockSignatureHeader carries "t=<unix seconds>,v1=<hex HMAC-SHA256>" over "<t>.<raw body>" with
// BILLING_MOCK_WEBHOOK_SECRET. The format is ours, made up for the simulator; it describes no real
// provider.
const MockSignatureHeader = "X-Mock-Signature"

// MockTolerance is how old (or how far ahead) a signed timestamp may be.
const MockTolerance = 5 * time.Minute

// MockNotification is the body of a mock webhook.
type MockNotification struct {
	EventID     string    `json:"event_id"`
	ProviderRef string    `json:"provider_ref"`
	Status      Status    `json:"status"`
	Amount      int64     `json:"amount"`
	OccurredAt  time.Time `json:"occurred_at"`
}

// Mock is the sandbox provider: invoices exist only locally and are paid by a signed notification (the
// admin simulator "Tandai dibayar", or a test). No real money moves.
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

func (Mock) Code() string { return MockCode }

// CreateInvoice derives the reference from the invoice id.
func (Mock) CreateInvoice(_ context.Context, req InvoiceRequest) (Invoice, error) {
	if req.Amount <= 0 {
		return Invoice{}, fmt.Errorf("mock invoice: amount must be positive")
	}
	return Invoice{ProviderRef: "MOCKINV-" + strings.ReplaceAll(req.InvoiceID.String(), "-", "")}, nil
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
func (m Mock) ParseWebhook(h http.Header, body []byte) (WebhookEvent, error) {
	if len(m.Secret) == 0 {
		return WebhookEvent{}, fmt.Errorf("%w: no secret configured", ErrSignature)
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
		return WebhookEvent{}, fmt.Errorf("%w: missing or malformed header", ErrSignature)
	}
	if !hmac.Equal([]byte(sig), []byte(m.mac(ts, body))) {
		return WebhookEvent{}, fmt.Errorf("%w: mismatch", ErrSignature)
	}
	if d := m.now().Sub(time.Unix(sec, 0)); d > MockTolerance || d < -MockTolerance {
		return WebhookEvent{}, fmt.Errorf("%w: timestamp outside %s", ErrSignature, MockTolerance)
	}
	var n MockNotification
	if err := json.Unmarshal(body, &n); err != nil {
		return WebhookEvent{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if n.EventID == "" || len(n.EventID) > 100 || n.ProviderRef == "" || len(n.ProviderRef) > 100 {
		return WebhookEvent{}, fmt.Errorf("%w: event_id and provider_ref are required", ErrMalformed)
	}
	switch n.Status {
	case StatusPaid:
		if n.Amount <= 0 || n.Amount > 2_000_000_000 {
			return WebhookEvent{}, fmt.Errorf("%w: a paid notification needs a positive amount", ErrMalformed)
		}
	case StatusFailed:
	default:
		return WebhookEvent{}, fmt.Errorf("%w: unknown status %q", ErrMalformed, n.Status)
	}
	if n.OccurredAt.IsZero() {
		n.OccurredAt = m.now()
	}
	return WebhookEvent{EventID: n.EventID, ProviderRef: n.ProviderRef, Status: n.Status, Amount: n.Amount, OccurredAt: n.OccurredAt.UTC()}, nil
}
