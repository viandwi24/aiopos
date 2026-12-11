// Package provider is the adapter boundary of payment providers (ADR-0012,
// docs/architecture/payments.md section 2). An adapter translates between our model and one
// provider's API; it knows nothing about orders, shifts or reports.
//
// Only the mock adapters (Mock and Mock2, the second proves the abstraction) exist: the QRIS provider
// is not chosen yet (docs/delivery/open-questions.md Q3), and provider API details are never written
// from memory (AGENTS.md rule 8). A real adapter is a new file implementing Provider, registered in
// the payments registry under its code (PKG-03).
package provider

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Capabilities says what an adapter can do. A missing capability means the flow falls back to
// the manual path (for example a refund recorded as manual, payments.md section 5).
type Capabilities struct {
	QRISDynamic bool
	Cancel      bool
	// CancelTombstone: cancelling a reference whose create has not arrived (or is still running) leaves a
	// tombstone, so a late create with that reference is refused. Without it a cancel that "succeeds" proves
	// nothing about a create that timed out, and the fallback after a timeout is never used (payments.md 6).
	CancelTombstone bool
	StatusQuery     bool
	Refund          bool
}

// ChargeRequest asks for one dynamic QRIS charge with a fixed amount. IntentID is our reference: an
// adapter passes it as the merchant reference so a retried request does not make a second charge.
type ChargeRequest struct {
	IntentID  uuid.UUID
	Amount    int64 // rupiah
	ExpiresAt time.Time
}

// Charge is the provider's answer: its reference and the QR content the device renders.
type Charge struct {
	ProviderRef string
	QRPayload   string
	// QRExpiresAt is when the QR itself stops working, when the provider says (Piti: qris.expires_at, minutes);
	// nil when it lives as long as the charge.
	QRExpiresAt *time.Time
}

// QRRenewer is implemented by adapters whose QR expires before the charge: it returns a new QR for the same charge
// (Piti: POST /v1/payments/{id}/qris returns the payment unchanged while the QR has more than 30 seconds left).
type QRRenewer interface {
	RenewQR(ctx context.Context, providerRef string) (Charge, error)
}

// Status of a charge, as an adapter reports it.
type Status string

const (
	StatusPending Status = "pending"
	StatusPaid    Status = "paid"
	StatusFailed  Status = "failed"
	StatusExpired Status = "expired"
)

// WebhookEvent is a verified notification. EventID is unique per provider (the inbox key).
type WebhookEvent struct {
	EventID     string
	ProviderRef string
	Status      Status
	Amount      int64 // what the provider took; 0 when the status carries no money
	OccurredAt  time.Time
	// Ignored marks a verified notification that is not about a QRIS charge (a refund result, a merchant
	// verification, a test event, a type this server does not know). It is acknowledged and stored in the
	// inbox, nothing else happens. Status and ProviderRef are empty then.
	Ignored bool
	// MerchantID is the sub-merchant the provider says the charge belongs to (Piti: data.business_id). The
	// service compares it with the merchant of the business it found by the charge reference; empty when
	// the provider has no such notion.
	MerchantID string
	// Reference is the order reference the charge was made with (Piti: data.reference, our intent id). It lets the
	// service find an intent whose provider_ref was never stored (the answer to our create was lost).
	Reference string
	// MerchantEvent is the sub-merchant a merchant.* notification is about; Ignored is also set. The service
	// refreshes that merchant from the provider.
	MerchantEvent string
}

// Provider is one payment provider adapter.
type Provider interface {
	Code() string
	Capabilities() Capabilities
	CreateCharge(ctx context.Context, req ChargeRequest) (Charge, error)
	QueryStatus(ctx context.Context, providerRef string) (Status, error)
	CancelCharge(ctx context.Context, providerRef string) error
	// ParseWebhook verifies the signature and decodes the notification. A bad or stale signature
	// returns an error wrapping ErrSignature; a body that is not a notification ErrMalformed.
	ParseWebhook(h http.Header, body []byte) (WebhookEvent, error)
}

var (
	// ErrSignature: the notification is not signed by the provider (or the signature is too old).
	ErrSignature = errors.New("payment provider: invalid webhook signature")
	// ErrMalformed: the notification is signed but not understood.
	ErrMalformed = errors.New("payment provider: malformed webhook")
	// ErrUnsupported: the adapter lacks the capability.
	ErrUnsupported = errors.New("payment provider: not supported")
)

var (
	// ErrRejected: the provider answered that it made no charge (a refusal). Wrap it so a fallback
	// may be tried safely (payments.md section 6 rule 2).
	ErrRejected = errors.New("payment provider: charge rejected")
	// ErrNotConfigured: the adapter cannot be called at all (no credentials); nothing was sent.
	ErrNotConfigured = errors.New("payment provider: not configured")
)

// Outcome of a failed CreateCharge: whether the provider may still hold a payable charge.
type Outcome int

const (
	// OutcomeFailed: surely no charge exists (ErrRejected, ErrNotConfigured).
	OutcomeFailed Outcome = iota
	// OutcomeUnknown: a timeout, a dropped connection or anything else: a charge may exist.
	OutcomeUnknown
)

// Classify says what a CreateCharge error means for the fallback rules. Anything not known to be a
// definite failure is unknown: when in doubt, never assume that no charge was made.
func Classify(err error) Outcome {
	if errors.Is(err, ErrRejected) || errors.Is(err, ErrNotConfigured) {
		return OutcomeFailed
	}
	return OutcomeUnknown
}

// RefDeriver is implemented by adapters whose charge reference follows from our intent id alone (they
// pass it as the merchant reference). Only then can a charge whose answer never arrived be named,
// and cancelled, which is what makes a fallback after a timeout possible.
//
// Contract for the fallback after a timeout (payments.md section 6): the adapter must also set
// Capabilities.CancelTombstone, meaning CancelCharge(ref) for a reference whose create has not arrived, or
// is still running, leaves a tombstone so that create is refused. CancelCharge returns nil only when the
// charge is gone or tombstoned; when the provider cannot promise that, it returns an error (ErrNotFound
// style answers included) and the answer is treated as unknown, which forbids the fallback.
type RefDeriver interface {
	ChargeRef(intentID uuid.UUID) string
}

// SettlementLine is one settled transaction as the provider reports it. Fee is the provider's number.
type SettlementLine struct {
	ProviderRef     string
	PaidAt          time.Time
	SettlementDate  time.Time // a calendar day (UTC midnight)
	Gross, Fee, Net int64
}

// SettlementRequest asks for the lines of a business whose payment time falls in [From, To).
type SettlementRequest struct {
	BusinessID uuid.UUID
	From, To   time.Time
}

// SettlementSource is implemented by adapters that can list their settlement through an API.
type SettlementSource interface {
	FetchSettlement(ctx context.Context, req SettlementRequest) ([]SettlementLine, error)
}

// Ledger reads the notification bodies the provider has sent for one business: how the mock
// providers know what they "settled". A real adapter calls the provider's own API instead.
type Ledger func(ctx context.Context, businessID uuid.UUID) ([][]byte, error)

// SimulatedEvent is what a dev simulator asks a mock adapter to sign.
type SimulatedEvent struct {
	EventID     string
	ProviderRef string
	Status      Status
	Amount, Fee int64
	OccurredAt  time.Time
	SignedAt    time.Time
}

// Simulable is implemented by mock adapters: they build a signed notification for the dev simulator.
type Simulable interface {
	SimulateNotification(ev SimulatedEvent) (http.Header, []byte, error)
}

// Tombstones is the mock providers' memory of cancelled references. A real adapter must give the same
// guarantee at the provider (or not claim Capabilities.CancelTombstone). It lives in memory: a restart
// forgets it, which is fine for a sandbox that cannot lose money. A nil *Tombstones is valid and empty.
type Tombstones struct {
	mu   sync.Mutex
	refs map[string]struct{}
}

// Mark records that ref was cancelled; a later create with it must be refused.
func (t *Tombstones) Mark(ref string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.refs == nil {
		t.refs = map[string]struct{}{}
	}
	t.refs[ref] = struct{}{}
}

// Has reports whether ref was cancelled.
func (t *Tombstones) Has(ref string) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.refs[ref]
	return ok
}

// Account is what an account-bound adapter needs to know about one business's account at the provider
// (CORE-38, ADR-0023). The service builds it from payment_provider_accounts; the secrets are decrypted just
// for the call and never logged.
type Account struct {
	BusinessID  uuid.UUID
	ID          uuid.UUID
	MerchantRef string // the provider's id of the sub-merchant (platform account)
	// APIKey and WebhookSecret are the business's own keys (own-keys account); empty for a platform account.
	APIKey, WebhookSecret string
}

// AccountBound is implemented by adapters whose behaviour depends on the business's account: a platform
// gateway acting for a sub-merchant, or a gateway used with the business's own keys. The registry keeps one
// base instance per code; ForAccount returns the instance bound to one business, which the charge flow calls.
// The base instance alone must refuse to charge (ErrNotConfigured), so a charge can never run unbound.
type AccountBound interface {
	Provider
	ForAccount(acct Account) (Provider, error)
}

// RefundStatus of a refund at the provider.
type RefundStatus string

const (
	RefundPending   RefundStatus = "pending"
	RefundSucceeded RefundStatus = "succeeded"
	RefundFailed    RefundStatus = "failed"
)

// RefundRequest asks the provider to return money of one paid charge. RefundID is our id of the refund and
// doubles as the idempotency key, so a retry never refunds twice. Amount 0 means everything that is left.
type RefundRequest struct {
	ProviderRef string
	RefundID    uuid.UUID
	Amount      int64 // rupiah
	Reason      string
}

// RefundResult is the provider's answer. A live refund may stay pending until the provider has sent the money.
type RefundResult struct {
	ProviderRefundID string
	Status           RefundStatus
	Amount           int64
}

// Refunder is implemented by adapters that can refund through an API (Capabilities.Refund). It is optional so
// the mock adapters stay as they are; a caller type-asserts it (payments.md section 5).
type Refunder interface {
	Refund(ctx context.Context, req RefundRequest) (RefundResult, error)
}

// RefundQuerier is implemented by adapters whose refunds can stay pending: it asks the provider how one refund
// stands now (the provider refund id comes from RefundResult.ProviderRefundID). Piti live refunds are processed by
// Piti by hand and drawn from the unsettled balance, so the server polls instead of assuming (payments.md section 5).
type RefundQuerier interface {
	QueryRefund(ctx context.Context, providerRef, providerRefundID string) (RefundResult, error)
}
