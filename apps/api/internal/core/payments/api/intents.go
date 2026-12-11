package api

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Intent statuses (payment_intents.status).
const (
	IntentPending   = "pending"
	IntentCaptured  = "captured"
	IntentExpired   = "expired"
	IntentCancelled = "cancelled"
	IntentFailed    = "failed"
)

// Why money is an orphan payment (US-064).
const (
	OrphanPaidAfterClose = "paid_after_close" // paid after the intent was cancelled or expired
	OrphanAmountMismatch = "amount_mismatch"  // the provider took a different amount than asked
	OrphanNotAttached    = "not_attached"     // paid, but no sale used it within the grace period
)

// How the owner settled an orphan payment.
const (
	ResolutionLinked          = "linked"
	ResolutionRefundedOutside = "refunded_outside"
)

// Audit actions of the orphan screen.
const (
	AuditOrphanLinked          = "payment.orphan_linked"
	AuditOrphanRefundedOutside = "payment.orphan_refunded_outside"
)

// Defaults (assumed, docs/PROJECT.md): the mock's intent lifetime (CORE-17 rule 3) and the grace
// before captured, unused money is listed as an orphan.
const (
	DefaultIntentTTL   = 15 * time.Minute
	DefaultOrphanAfter = 30 * time.Minute
	MaxNoteLength      = 200
)

// Intent is one QRIS payment intent.
type Intent struct {
	ID, BusinessID, OutletID, DeviceID, OrderID uuid.UUID
	MethodCode, ProviderCode                    string
	ProviderRef                                 string // empty until the provider answered
	Amount                                      int64
	CapturedAmount                              *int64
	Status                                      string
	QRPayload                                   string
	LateCapture                                 bool
	ExpiresAt, CreatedAt                        time.Time
	QRExpiresAt                                 *time.Time // when the QR itself stops working (Piti: minutes); nil: with the intent
	CapturedAt, ClosedAt                        *time.Time
	PaymentID                                   *uuid.UUID
}

// CreateIntent is what a device asks for.
type CreateIntent struct {
	ID, OrderID, ActorID uuid.UUID
	MethodCode           string
	Amount               int64
}

// CreateGuestIntent is what a module asks for a customer without a device (QR order, pay now). The module
// chooses the id, the order id the intent is for (the bill the till will make) and an enabled QRIS method.
type CreateGuestIntent struct {
	ID, OrderID, BusinessID, OutletID uuid.UUID
	MethodCode                        string
	Amount                            int64
}

// GuestCharges makes QRIS charges for customers without a cashier or a device. Reading, cancelling and
// simulating the intent go through Intents (only the business id of the Device is used).
type GuestCharges interface {
	// Enabled says whether a provider is configured (PAYMENT_PROVIDER is not none).
	Enabled() bool
	// Simulator says whether Intents.Simulate works (the mock provider, dev and staging).
	Simulator() bool
	// CreateGuest makes (or returns, for the same id) the intent and its charge.
	CreateGuest(ctx context.Context, in CreateGuestIntent) (Intent, error)
}

// Device is the calling device, from its token.
type Device struct {
	BusinessID, OutletID, DeviceID uuid.UUID
}

// IntentFilter narrows the admin list. Outlets nil: every outlet.
type IntentFilter struct {
	Status  string
	Outlets []uuid.UUID
	Limit   int
	Cursor  string
}

// Resolution is how an orphan was settled.
type Resolution struct {
	Action     string
	OrderID    *uuid.UUID
	PaymentID  *uuid.UUID
	Note       string
	ResolvedBy uuid.UUID
	ResolvedAt time.Time
}

// Orphan is captured money no sale uses.
type Orphan struct {
	Intent     Intent
	Reason     string
	Resolution *Resolution
}

// Problem codes (docs/architecture/api-conventions.md section 3). Never rename one.
var (
	ErrIntentNotFound      = apperr.New(apperr.KindNotFound, "payment_intent_not_found", "Tagihan tidak ditemukan")
	ErrIntentConflict      = apperr.New(apperr.KindConflict, "payment_intent_conflict", "ID tagihan sudah dipakai untuk tagihan lain")
	ErrMethodUnsupported   = apperr.New(apperr.KindUnprocessable, "payment_method_unsupported", "Metode ini tidak bisa membuat tagihan QRIS")
	ErrUnknownActor        = apperr.New(apperr.KindUnprocessable, "unknown_actor", "Kasir bukan anggota aktif usaha ini")
	ErrProviderUnavailable = apperr.New(apperr.KindUnavailable, "payment_provider_unavailable", "QRIS sedang tidak bisa dipakai")
	ErrProviderUnknown     = apperr.New(apperr.KindNotFound, "payment_provider_unknown", "Penyedia pembayaran tidak dikenal")
	ErrInvalidSignature    = apperr.New(apperr.KindUnauthenticated, "invalid_signature", "Tanda tangan notifikasi tidak valid")
	ErrOrphanNotFound      = apperr.New(apperr.KindNotFound, "orphan_not_found", "Pembayaran yatim tidak ditemukan")
	ErrOrphanResolved      = apperr.New(apperr.KindConflict, "orphan_resolved", "Pembayaran yatim ini sudah diselesaikan")
	ErrOrderNotFound       = apperr.New(apperr.KindNotFound, "order_not_found", "Pesanan tidak ditemukan")
	ErrOrderOverpaid       = apperr.New(apperr.KindUnprocessable, "order_overpaid", "Pembayaran melebihi sisa tagihan pesanan")
	ErrOrderNotLinkable    = apperr.New(apperr.KindUnprocessable, "order_not_linkable", "Pembayaran hanya bisa ditautkan ke pesanan terbuka atau lunas")
	ErrSimulatorOff        = apperr.New(apperr.KindNotFound, "not_found", "Simulator pembayaran tidak aktif")
)

// Intents is the QRIS flow (CORE-17) and the orphan screen (US-064).
type Intents interface {
	// Create makes (or returns, for the same id and request) the intent of a device. created is
	// false for a resend.
	Create(ctx context.Context, d Device, in CreateIntent) (it Intent, created bool, err error)
	Get(ctx context.Context, d Device, id uuid.UUID) (Intent, error)
	Cancel(ctx context.Context, d Device, id uuid.UUID) (Intent, error)
	// RenewQR gives a pending intent a current QR for the same charge (ErrQRNotRenewable when its provider has no such call).
	RenewQR(ctx context.Context, d Device, id uuid.UUID) (Intent, error)
	// HandleWebhook stores, verifies and applies one provider notification. The business comes
	// from the intent the notification names. Duplicates are no-ops.
	HandleWebhook(ctx context.Context, provider string, h http.Header, body []byte) error

	List(ctx context.Context, businessID uuid.UUID, f IntentFilter) (items []Intent, next string, err error)
	Orphans(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, resolved bool) ([]Orphan, error)
	Link(ctx context.Context, businessID, intentID, orderID uuid.UUID, note string, scope auth.OutletScope, by Actor) (Orphan, error)
	RefundedOutside(ctx context.Context, businessID, intentID uuid.UUID, note string, scope auth.OutletScope, by Actor) (Orphan, error)
	// Simulate sends a signed mock notification for an intent of the business (dev and staging
	// with PAYMENT_PROVIDER=mock only; ErrSimulatorOff otherwise). outcome: paid, failed, expired.
	Simulate(ctx context.Context, businessID, intentID uuid.UUID, outcome string, amount *int64) (Intent, error)
	// SimulateWithFee is Simulate with the fee the mock provider reports for a paid notification (nil: none).
	SimulateWithFee(ctx context.Context, businessID, intentID uuid.UUID, outcome string, amount, fee *int64) (Intent, error)
}

// ErrQRNotRenewable: the intent is not pending, has no charge yet, or its provider's QR does not expire early.
var ErrQRNotRenewable = apperr.New(apperr.KindConflict, "qr_not_renewable", "QR tidak bisa diperbarui")
