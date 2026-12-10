package provider

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// MockCode is the provider code of the simulator (ONLINE_ORDERS_PROVIDER=mock).
const MockCode = "mock"

// MockSignatureHeader carries "t=<unix seconds>,v1=<hex HMAC-SHA256>" over "<t>.<raw body>" with
// ONLINE_ORDERS_MOCK_WEBHOOK_SECRET. The format is ours, made up for the simulator, like the QRIS mock of
// core/payments; it describes no real partner.
const MockSignatureHeader = "X-Mock-Signature"

// MockTolerance is how far a signed timestamp may be from now; an old notification replayed later is refused.
const MockTolerance = 5 * time.Minute

// MockNotification is the body of a mock webhook.
type MockNotification struct {
	EventID      string    `json:"event_id"`
	StoreRef     string    `json:"store_ref"`
	ConnectCode  string    `json:"connect_code"`
	ExternalRef  string    `json:"external_ref"`
	CustomerName string    `json:"customer_name"`
	Note         string    `json:"note"`
	Lines        []Line    `json:"lines"`
	OccurredAt   time.Time `json:"occurred_at"`
}

// Mock is the sandbox provider.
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

// ConnectCode implements ConnectCoder: HMAC-SHA256 over "connect:<channel id>:<store ref>" with the webhook secret,
// 32 hex characters. Only we can issue it, so a business that types another's store reference cannot receive its orders.
func (m Mock) ConnectCode(channelID uuid.UUID, storeRef string) string {
	h := hmac.New(sha256.New, m.Secret)
	h.Write([]byte("connect:" + channelID.String() + ":" + storeRef))
	return hex.EncodeToString(h.Sum(nil))[:32]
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
func (m Mock) ParseWebhook(h http.Header, body []byte) (Incoming, error) {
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
	if n.EventID == "" || len(n.EventID) > 100 || n.StoreRef == "" || len(n.StoreRef) > 100 {
		return Incoming{}, fmt.Errorf("%w: event_id and store_ref are required", ErrMalformed)
	}
	if len(n.ExternalRef) > 100 || utf8.RuneCountInString(n.CustomerName) > 100 || utf8.RuneCountInString(n.Note) > 500 {
		return Incoming{}, fmt.Errorf("%w: text too long", ErrMalformed)
	}
	if len(n.Lines) == 0 || len(n.Lines) > MaxLines {
		return Incoming{}, fmt.Errorf("%w: 1 to %d lines", ErrMalformed, MaxLines)
	}
	var total int64
	for _, l := range n.Lines {
		if strings.TrimSpace(l.Name) == "" || utf8.RuneCountInString(l.Name) > 200 || len(l.SKU) > 100 {
			return Incoming{}, fmt.Errorf("%w: line name or sku", ErrMalformed)
		}
		if l.QtyMilli < 1000 || l.QtyMilli%1000 != 0 || l.QtyMilli > MaxLineQty {
			return Incoming{}, fmt.Errorf("%w: qty_milli must be a whole number of units", ErrMalformed)
		}
		if l.UnitPrice < 0 || l.UnitPrice > MaxUnitPrice {
			return Incoming{}, fmt.Errorf("%w: unit_price", ErrMalformed)
		}
		total += l.UnitPrice * (l.QtyMilli / 1000)
		if total > MaxTotal {
			return Incoming{}, fmt.Errorf("%w: order too large", ErrMalformed)
		}
	}
	if n.OccurredAt.IsZero() {
		n.OccurredAt = m.now()
	}
	return Incoming{
		EventID: n.EventID, StoreRef: n.StoreRef, ConnectCode: n.ConnectCode, ExternalRef: n.ExternalRef, CustomerName: n.CustomerName,
		Note: n.Note, Lines: n.Lines, OccurredAt: n.OccurredAt.UTC(),
	}, nil
}
