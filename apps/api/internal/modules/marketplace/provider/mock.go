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
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// MockCode is the provider code of the simulator (MARKETPLACE_PROVIDER=mock).
const MockCode = "mock"

// MockSignatureHeader carries "t=<unix seconds>,v1=<hex HMAC-SHA256>" over "<t>.<raw body>" with
// MARKETPLACE_MOCK_WEBHOOK_SECRET. The format is ours, made up for the simulator, like the mocks of the other
// modules; it describes no real partner.
const MockSignatureHeader = "X-Mock-Signature"

// MockTolerance is how far a signed timestamp may be from now; an old notification replayed later is refused.
const MockTolerance = 5 * time.Minute

// Behaviour of the mock's push, chosen by the listing reference so a test or a demo can see a failure.
const (
	// MockFailPrefix: the push fails with a temporary error (retried with backoff).
	MockFailPrefix = "FAIL-"
	// MockRejectPrefix: the push is refused for good (ErrPermanent).
	MockRejectPrefix = "REJECT-"
)

// MockNotification is the body of a mock webhook.
type MockNotification struct {
	EventID      string    `json:"event_id"`
	Type         string    `json:"type"`
	ShopRef      string    `json:"shop_ref"`
	ConnectCode  string    `json:"connect_code"`
	OrderRef     string    `json:"order_ref"`
	CustomerName string    `json:"customer_name"`
	Note         string    `json:"note"`
	Lines        []Line    `json:"lines"`
	OccurredAt   time.Time `json:"occurred_at"`
}

// Mock is the sandbox provider. It records the pushes it takes, ignoring a repeat of an idempotency key like a
// real API is expected to, so tests and the demo can see exactly what the module sent.
type Mock struct {
	Secret []byte
	Now    func() time.Time

	mu         sync.Mutex
	pushes     []PushRequest
	seen       map[string]bool
	duplicates int
	attempts   int
}

// NewMock returns the sandbox provider signing with secret.
func NewMock(secret []byte) *Mock { return &Mock{Secret: secret, seen: map[string]bool{}} }

func (m *Mock) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Code implements Provider.
func (*Mock) Code() string { return MockCode }

// Sign returns the header value for body at time t.
func (m *Mock) Sign(body []byte, t time.Time) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	return "t=" + ts + ",v1=" + m.mac(ts, body)
}

func (m *Mock) mac(ts string, body []byte) string {
	h := hmac.New(sha256.New, m.Secret)
	h.Write([]byte(ts))
	h.Write([]byte("."))
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// ConnectCode implements ConnectCoder: the first 32 hex of HMAC-SHA256 over "connect:<shop id>:<shop ref>" with the
// webhook secret. Only we can issue it; the owner reads it in the admin and gives it to the provider.
func (m *Mock) ConnectCode(shopID uuid.UUID, shopRef string) string {
	h := hmac.New(sha256.New, m.Secret)
	h.Write([]byte("connect:" + shopID.String() + ":" + shopRef))
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// Pushes returns the pushes the mock accepted (a repeated idempotency key is not listed twice).
func (m *Mock) Pushes() []PushRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]PushRequest(nil), m.pushes...)
}

// Calls returns how many times PushStock was called and how many of them repeated a key already taken.
func (m *Mock) Calls() (attempts, duplicates int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.attempts, m.duplicates
}

// Reset forgets the recorded pushes (tests).
func (m *Mock) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pushes, m.seen, m.duplicates, m.attempts = nil, map[string]bool{}, 0, 0
}

// PushStock implements Provider: it records the push. A listing reference that starts with MockFailPrefix fails
// temporarily and one that starts with MockRejectPrefix is refused for good.
func (m *Mock) PushStock(ctx context.Context, req PushRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.attempts++
	switch {
	case strings.HasPrefix(req.ListingRef, MockFailPrefix):
		return fmt.Errorf("mock marketplace: temporary failure for %s", req.ListingRef)
	case strings.HasPrefix(req.ListingRef, MockRejectPrefix):
		return fmt.Errorf("%w: listing %s is closed", ErrPermanent, req.ListingRef)
	}
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	if m.seen[req.IdempotencyKey] {
		m.duplicates++
		return nil
	}
	m.seen[req.IdempotencyKey] = true
	m.pushes = append(m.pushes, req)
	return nil
}

// ParseWebhook implements Provider.
func (m *Mock) ParseWebhook(h http.Header, body []byte) (Incoming, error) {
	if len(m.Secret) == 0 {
		return Incoming{}, fmt.Errorf("%w: no secret configured", ErrSignature)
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
		return Incoming{}, fmt.Errorf("%w: missing or malformed header", ErrSignature)
	}
	if !hmac.Equal([]byte(sig), []byte(m.mac(ts, body))) {
		return Incoming{}, fmt.Errorf("%w: mismatch", ErrSignature)
	}
	if d := m.now().Sub(time.Unix(sec, 0)); d > MockTolerance || d < -MockTolerance {
		return Incoming{}, fmt.Errorf("%w: timestamp outside %s", ErrSignature, MockTolerance)
	}
	var n MockNotification
	if err := json.Unmarshal(body, &n); err != nil {
		return Incoming{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if n.EventID == "" || len(n.EventID) > 100 || n.ShopRef == "" || len(n.ShopRef) > 100 || n.OrderRef == "" || len(n.OrderRef) > 100 {
		return Incoming{}, fmt.Errorf("%w: event_id, shop_ref and order_ref are required", ErrMalformed)
	}
	if utf8.RuneCountInString(n.CustomerName) > 100 || utf8.RuneCountInString(n.Note) > 500 {
		return Incoming{}, fmt.Errorf("%w: text too long", ErrMalformed)
	}
	switch n.Type {
	case EventOrderCancelled:
		n.Lines = nil
	case EventOrderCreated:
		if err := checkLines(n.Lines); err != nil {
			return Incoming{}, err
		}
	default:
		return Incoming{}, fmt.Errorf("%w: unknown type %q", ErrMalformed, n.Type)
	}
	if n.OccurredAt.IsZero() {
		n.OccurredAt = m.now()
	}
	return Incoming{
		EventID: n.EventID, Type: n.Type, ShopRef: n.ShopRef, ConnectCode: n.ConnectCode, OrderRef: n.OrderRef, CustomerName: n.CustomerName,
		Note: n.Note, Lines: n.Lines, OccurredAt: n.OccurredAt.UTC(),
	}, nil
}

func checkLines(lines []Line) error {
	if len(lines) == 0 || len(lines) > MaxLines {
		return fmt.Errorf("%w: 1 to %d lines", ErrMalformed, MaxLines)
	}
	var total int64
	for _, l := range lines {
		if l.ListingRef == "" || len(l.ListingRef) > 100 || len(l.SKU) > 100 ||
			strings.TrimSpace(l.Name) == "" || utf8.RuneCountInString(l.Name) > 200 {
			return fmt.Errorf("%w: line listing_ref, sku or name", ErrMalformed)
		}
		if l.Qty < 1 || l.Qty > MaxLineQty {
			return fmt.Errorf("%w: qty must be 1 to %d", ErrMalformed, MaxLineQty)
		}
		if l.UnitPrice < 0 || l.UnitPrice > MaxUnitPrice {
			return fmt.Errorf("%w: unit_price", ErrMalformed)
		}
		total += l.UnitPrice * l.Qty
		if total > MaxTotal {
			return fmt.Errorf("%w: order too large", ErrMalformed)
		}
	}
	return nil
}
