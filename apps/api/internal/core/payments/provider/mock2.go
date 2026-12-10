package provider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Mock2Code is the provider code of the second sandbox provider (PAYMENT_MOCK2_ENABLED). It exists to
// prove that the adapter interface carries a provider with its own signature scheme, notification
// shape and references (PKG-03). Like Mock, the format is ours, made up; it describes no real provider.
const Mock2Code = "mock2"

// Mock2 headers: the signature does not carry the time, a second header does.
const (
	Mock2SignatureHeader = "X-Mock2-Signature" // "v2=" + base64(HMAC-SHA256(secret, "<t>|<body>"))
	Mock2TimestampHeader = "X-Mock2-Timestamp" // unix seconds
)

// Mock2Notification is the body of a mock2 webhook: other field names and states than Mock.
type Mock2Notification struct {
	ID        string    `json:"id"`
	Charge    string    `json:"charge"`
	State     string    `json:"state"` // settled, failed or expired
	AmountIDR int64     `json:"amount_idr"`
	FeeIDR    int64     `json:"fee_idr,omitempty"`
	Time      time.Time `json:"time"`
}

// Mock2 is the second sandbox provider; see Mock for the shared ideas.
type Mock2 struct {
	Secret []byte
	Now    func() time.Time
	// Ledger feeds FetchSettlement; SettleDays is the mock payout delay (2 when zero).
	Ledger     Ledger
	SettleDays int
	// Tombs makes cancel leave a tombstone (nil: no tombstone, the capability is off).
	Tombs *Tombstones
}

var (
	_ Provider         = Mock2{}
	_ RefDeriver       = Mock2{}
	_ SettlementSource = Mock2{}
	_ Simulable        = Mock2{}
)

func (m Mock2) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (Mock2) Code() string { return Mock2Code }

func (m Mock2) Capabilities() Capabilities {
	return Capabilities{QRISDynamic: true, Cancel: true, CancelTombstone: m.Tombs != nil}
}

// ChargeRef implements RefDeriver.
func (Mock2) ChargeRef(id uuid.UUID) string { return "M2-" + strings.ReplaceAll(id.String(), "-", "") }

func (m Mock2) CreateCharge(_ context.Context, req ChargeRequest) (Charge, error) {
	if req.Amount <= 0 {
		return Charge{}, fmt.Errorf("%w: amount must be positive", ErrRejected)
	}
	ref := m.ChargeRef(req.IntentID)
	if m.Tombs.Has(ref) {
		return Charge{}, fmt.Errorf("%w: charge %s was cancelled", ErrRejected, ref)
	}
	return Charge{ProviderRef: ref, QRPayload: fmt.Sprintf("MOCK2-QRIS|%s|%d|%d", ref, req.Amount, req.ExpiresAt.Unix())}, nil
}

func (Mock2) QueryStatus(context.Context, string) (Status, error) { return StatusPending, nil }

// CancelCharge leaves a tombstone for the reference (when Tombs is set), whether or not it was ever created.
func (m Mock2) CancelCharge(_ context.Context, ref string) error {
	m.Tombs.Mark(ref)
	return nil
}

func (m Mock2) mac(ts string, body []byte) string {
	h := hmac.New(sha256.New, m.Secret)
	h.Write([]byte(ts))
	h.Write([]byte("|"))
	h.Write(body)
	return "v2=" + base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// Sign returns the two header values for body at time t.
func (m Mock2) Sign(body []byte, t time.Time) (signature, timestamp string) {
	ts := strconv.FormatInt(t.Unix(), 10)
	return m.mac(ts, body), ts
}

func (m Mock2) ParseWebhook(h http.Header, body []byte) (WebhookEvent, error) {
	if len(m.Secret) == 0 {
		return WebhookEvent{}, fmt.Errorf("%w: no secret configured", ErrSignature)
	}
	ts, sig := h.Get(Mock2TimestampHeader), h.Get(Mock2SignatureHeader)
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return WebhookEvent{}, fmt.Errorf("%w: missing or malformed headers", ErrSignature)
	}
	if !hmac.Equal([]byte(sig), []byte(m.mac(ts, body))) {
		return WebhookEvent{}, fmt.Errorf("%w: mismatch", ErrSignature)
	}
	if d := m.now().Sub(time.Unix(sec, 0)); d > MockTolerance || d < -MockTolerance {
		return WebhookEvent{}, fmt.Errorf("%w: timestamp outside %s", ErrSignature, MockTolerance)
	}
	var n Mock2Notification
	if err := json.Unmarshal(body, &n); err != nil {
		return WebhookEvent{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	if n.ID == "" || len(n.ID) > 100 || n.Charge == "" || len(n.Charge) > 100 {
		return WebhookEvent{}, fmt.Errorf("%w: id and charge are required", ErrMalformed)
	}
	var st Status
	switch n.State {
	case "settled":
		st = StatusPaid
		if n.AmountIDR <= 0 || n.AmountIDR > 2_000_000_000 || n.FeeIDR < 0 || n.FeeIDR > n.AmountIDR {
			return WebhookEvent{}, fmt.Errorf("%w: a settled notification needs a positive amount and a fee within it", ErrMalformed)
		}
	case "failed":
		st = StatusFailed
	case "expired":
		st = StatusExpired
	default:
		return WebhookEvent{}, fmt.Errorf("%w: unknown state %q", ErrMalformed, n.State)
	}
	if n.Time.IsZero() {
		n.Time = m.now()
	}
	return WebhookEvent{EventID: n.ID, ProviderRef: n.Charge, Status: st, Amount: n.AmountIDR, OccurredAt: n.Time.UTC()}, nil
}

// SimulateNotification implements Simulable.
func (m Mock2) SimulateNotification(ev SimulatedEvent) (http.Header, []byte, error) {
	state := "failed"
	switch ev.Status {
	case StatusPaid:
		state = "settled"
	case StatusExpired:
		state = "expired"
	}
	body, err := json.Marshal(Mock2Notification{ID: ev.EventID, Charge: ev.ProviderRef, State: state,
		AmountIDR: ev.Amount, FeeIDR: ev.Fee, Time: ev.OccurredAt})
	if err != nil {
		return nil, nil, err
	}
	sig, ts := m.Sign(body, ev.SignedAt)
	h := http.Header{}
	h.Set(Mock2SignatureHeader, sig)
	h.Set(Mock2TimestampHeader, ts)
	return h, body, nil
}

// FetchSettlement implements SettlementSource from the ledger, like Mock but with mock2's shape.
func (m Mock2) FetchSettlement(ctx context.Context, req SettlementRequest) ([]SettlementLine, error) {
	if m.Ledger == nil {
		return nil, ErrUnsupported
	}
	bodies, err := m.Ledger(ctx, req.BusinessID)
	if err != nil {
		return nil, err
	}
	days := m.SettleDays
	if days <= 0 {
		days = 2
	}
	var out []SettlementLine
	for _, b := range bodies {
		var n Mock2Notification
		if json.Unmarshal(b, &n) != nil || n.State != "settled" || n.Charge == "" {
			continue
		}
		at := n.Time.UTC()
		if at.Before(req.From) || !at.Before(req.To) {
			continue
		}
		out = append(out, SettlementLine{ProviderRef: n.Charge, PaidAt: at, SettlementDate: settleDay(at, days),
			Gross: n.AmountIDR, Fee: n.FeeIDR, Net: n.AmountIDR - n.FeeIDR})
	}
	return out, nil
}
