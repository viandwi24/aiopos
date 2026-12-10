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

	"github.com/google/uuid"
)

// MockCode is the provider code of the sandbox simulator (PAYMENT_PROVIDER=mock).
const MockCode = "mock"

// MockSignatureHeader carries the mock signature: "t=<unix seconds>,v1=<hex HMAC-SHA256>" over
// "<t>.<raw body>" with PAYMENT_MOCK_WEBHOOK_SECRET. This format is ours, made up for the
// simulator; it describes no real provider.
const MockSignatureHeader = "X-Mock-Signature"

// MockTolerance is how old (or how far ahead) a signed timestamp may be: an old notification
// replayed later is refused even with a valid signature. Duplicates inside the window are caught
// by the inbox (unique event id).
const MockTolerance = 5 * time.Minute

// MockNotification is the body of a mock webhook.
type MockNotification struct {
	EventID     string    `json:"event_id"`
	ProviderRef string    `json:"provider_ref"`
	Status      Status    `json:"status"` // paid, failed or expired
	Amount      int64     `json:"amount"`
	Fee         int64     `json:"fee,omitempty"` // the provider's fee for a paid notification; absent means none was reported
	OccurredAt  time.Time `json:"occurred_at"`
}

// Mock is the sandbox provider: charges are made locally and paid only through a signed
// notification (the dev simulator, POST /v1/payments/mock/simulate, or a test). The QR payload is
// a readable placeholder, not a QRIS string: no real payment app can pay it.
type Mock struct {
	Secret []byte
	Now    func() time.Time
	// Ledger feeds FetchSettlement (nil: no settlement API). SettleDays is how many days after the
	// payment (Asia/Jakarta date) the mock "pays out"; 1 when zero. A mock rule, not a real provider's.
	Ledger     Ledger
	SettleDays int
	// Tombs makes cancel leave a tombstone (nil: the cancel is a plain no-op and the capability is off).
	Tombs *Tombstones
}

func (m Mock) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (Mock) Code() string { return MockCode }

func (m Mock) Capabilities() Capabilities {
	return Capabilities{QRISDynamic: true, Cancel: true, CancelTombstone: m.Tombs != nil}
}

// CreateCharge derives the reference from the intent id, so a retry names the same charge.
func (m Mock) CreateCharge(_ context.Context, req ChargeRequest) (Charge, error) {
	if req.Amount <= 0 {
		return Charge{}, fmt.Errorf("mock charge: amount must be positive")
	}
	ref := Mock{}.ChargeRef(req.IntentID)
	if m.Tombs.Has(ref) {
		return Charge{}, fmt.Errorf("%w: charge %s was cancelled", ErrRejected, ref)
	}
	return Charge{
		ProviderRef: ref,
		QRPayload:   fmt.Sprintf("MOCK-QRIS|%s|%d|%d", ref, req.Amount, req.ExpiresAt.Unix()),
	}, nil
}

// ChargeRef implements RefDeriver: the reference follows from the intent id.
func (Mock) ChargeRef(id uuid.UUID) string { return "MOCK-" + strings.ReplaceAll(id.String(), "-", "") }

// QueryStatus has no remote state to ask: the mock learns everything from notifications.
func (Mock) QueryStatus(context.Context, string) (Status, error) { return StatusPending, nil }

// CancelCharge leaves a tombstone for the reference (when Tombs is set), whether or not it was ever created.
func (m Mock) CancelCharge(_ context.Context, ref string) error {
	m.Tombs.Mark(ref)
	return nil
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
		if n.Fee < 0 || n.Fee > n.Amount {
			return WebhookEvent{}, fmt.Errorf("%w: fee must be between 0 and the amount", ErrMalformed)
		}
	case StatusFailed, StatusExpired:
	default:
		return WebhookEvent{}, fmt.Errorf("%w: unknown status %q", ErrMalformed, n.Status)
	}
	if n.OccurredAt.IsZero() {
		n.OccurredAt = m.now()
	}
	return WebhookEvent{EventID: n.EventID, ProviderRef: n.ProviderRef, Status: n.Status, Amount: n.Amount, OccurredAt: n.OccurredAt.UTC()}, nil
}

var (
	_ RefDeriver       = Mock{}
	_ SettlementSource = Mock{}
	_ Simulable        = Mock{}
)

// SimulateNotification implements Simulable.
func (m Mock) SimulateNotification(ev SimulatedEvent) (http.Header, []byte, error) {
	body, err := json.Marshal(MockNotification{EventID: ev.EventID, ProviderRef: ev.ProviderRef, Status: ev.Status,
		Amount: ev.Amount, Fee: ev.Fee, OccurredAt: ev.OccurredAt})
	if err != nil {
		return nil, nil, err
	}
	h := http.Header{}
	h.Set(MockSignatureHeader, m.Sign(body, ev.SignedAt))
	return h, body, nil
}

// FetchSettlement implements SettlementSource from the ledger: every paid notification of the business
// in the window, with the gross and the fee the notification itself carried (never computed here).
func (m Mock) FetchSettlement(ctx context.Context, req SettlementRequest) ([]SettlementLine, error) {
	if m.Ledger == nil {
		return nil, ErrUnsupported
	}
	bodies, err := m.Ledger(ctx, req.BusinessID)
	if err != nil {
		return nil, err
	}
	days := m.SettleDays
	if days <= 0 {
		days = 1
	}
	var out []SettlementLine
	for _, b := range bodies {
		var n MockNotification
		if json.Unmarshal(b, &n) != nil || n.Status != StatusPaid || n.ProviderRef == "" {
			continue
		}
		at := n.OccurredAt.UTC()
		if at.Before(req.From) || !at.Before(req.To) {
			continue
		}
		out = append(out, SettlementLine{ProviderRef: n.ProviderRef, PaidAt: at, SettlementDate: settleDay(at, days),
			Gross: n.Amount, Fee: n.Fee, Net: n.Amount - n.Fee})
	}
	return out, nil
}

// settleDay is the Asia/Jakarta calendar day of at plus days, as a UTC-midnight date (a mock rule).
func settleDay(at time.Time, days int) time.Time {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	d := at.In(loc).AddDate(0, 0, days)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}
