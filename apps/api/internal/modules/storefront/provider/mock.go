package provider

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// MockCode is the provider code of the simulator (SHIPPING_PROVIDER=mock).
const MockCode = "mock"

// MockSignatureHeader carries "t=<unix seconds>,v1=<hex HMAC-SHA256>" over "<t>.<raw body>" with
// SHIPPING_MOCK_WEBHOOK_SECRET. The format is ours, made up for the simulator, like the mocks of the other modules;
// it describes no real courier.
const MockSignatureHeader = "X-Mock-Signature"

// MockTolerance is how far a signed timestamp may be from now; an old notification replayed later is refused.
const MockTolerance = 5 * time.Minute

// Services of the mock courier. The fees are made up so a tester can see the flow; they are labelled "contoh".
const (
	MockServiceRegular = "mock-reguler"
	MockServiceFast    = "mock-cepat"
)

// MockNotification is the body of a mock webhook.
type MockNotification struct {
	EventID     string    `json:"event_id"`
	ProviderRef string    `json:"provider_ref"`
	Status      string    `json:"status"`
	Note        string    `json:"note"`
	OccurredAt  time.Time `json:"occurred_at"`
}

// Mock is the sandbox courier. It records the bookings it takes so tests can see what the module sent.
type Mock struct {
	Secret []byte
	Now    func() time.Time

	mu       sync.Mutex
	bookings []BookRequest
}

// NewMock returns the sandbox courier signing with secret.
func NewMock(secret []byte) *Mock { return &Mock{Secret: secret} }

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

// Bookings returns the bookings the mock accepted.
func (m *Mock) Bookings() []BookRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]BookRequest(nil), m.bookings...)
}

// Quote implements Provider: two example services whose fee grows with the weight. Not a real tariff.
func (m *Mock) Quote(ctx context.Context, req QuoteRequest) ([]Rate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.DestCity) == "" {
		return nil, fmt.Errorf("%w: destination city is empty", ErrUnavailable)
	}
	kg := int64((req.WeightG + 999) / 1000)
	if kg < 1 {
		kg = 1
	}
	return []Rate{
		{Code: MockServiceRegular, Name: "Kurir Contoh Reguler (contoh)", Fee: 9000 + kg*2000, ETADays: 3, Sample: true},
		{Code: MockServiceFast, Name: "Kurir Contoh Cepat (contoh)", Fee: 15000 + kg*3000, ETADays: 1, Sample: true},
	}, nil
}

// Book implements Provider: a receipt number and a reference nobody can guess.
func (m *Mock) Book(ctx context.Context, req BookRequest) (Booking, error) {
	if err := ctx.Err(); err != nil {
		return Booking{}, err
	}
	if req.Service != MockServiceRegular && req.Service != MockServiceFast {
		return Booking{}, fmt.Errorf("%w: unknown service %q", ErrUnavailable, req.Service)
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Booking{}, err
	}
	m.mu.Lock()
	m.bookings = append(m.bookings, req)
	m.mu.Unlock()
	return Booking{
		TrackingNo:  "MOCK" + strings.ToUpper(hex.EncodeToString(b[:5])),
		ProviderRef: "SHP-" + base64.RawURLEncoding.EncodeToString(b[:]),
	}, nil
}

// ParseWebhook implements Provider.
func (m *Mock) ParseWebhook(h http.Header, body []byte) (Event, error) {
	if err := m.verify(h.Get(MockSignatureHeader), body); err != nil {
		return Event{}, err
	}
	var n MockNotification
	if err := json.Unmarshal(body, &n); err != nil {
		return Event{}, ErrMalformed
	}
	switch n.Status {
	case StatusPickedUp, StatusInTransit, StatusDelivered, StatusFailed:
	default:
		return Event{}, ErrMalformed
	}
	if n.EventID == "" || len(n.EventID) > 80 || len(n.ProviderRef) < 10 || len(n.ProviderRef) > 80 || utf8.RuneCountInString(n.Note) > MaxNote {
		return Event{}, ErrMalformed
	}
	return Event{EventID: n.EventID, ProviderRef: n.ProviderRef, Status: n.Status, Note: n.Note, OccurredAt: n.OccurredAt}, nil
}

func (m *Mock) verify(header string, body []byte) error {
	var ts, sig string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			ts = v
		case "v1":
			sig = v
		}
	}
	unix, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return ErrSignature
	}
	if d := m.now().Sub(time.Unix(unix, 0)); d > MockTolerance || d < -MockTolerance {
		return ErrSignature
	}
	want := m.mac(ts, body)
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return ErrSignature
	}
	return nil
}
