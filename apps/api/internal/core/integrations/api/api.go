// Package api is the public surface of the integrations domain: API keys for the public API and
// outgoing webhooks (docs/specs/public-api.md). The HTTP layer and the auth middleware call it.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Scopes of an API key. v1 is read only. Names are a contract: never rename one.
const (
	ScopeCatalogRead   = "catalog.read"
	ScopeOrdersRead    = "orders.read"
	ScopeCustomersRead = "customers.read"
	ScopeStockRead     = "stock.read"
	ScopeReportsRead   = "reports.read"
)

// Webhook status values.
const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
)

// Why an endpoint is disabled.
const (
	DisabledManual       = "manual"
	DisabledAutoFailures = "auto_failures"
)

// Delivery status values.
const (
	DeliveryPending   = "pending"
	DeliveryDelivered = "delivered"
	DeliveryFailed    = "failed"
	DeliveryDead      = "dead"
)

// EventPing is the test event of "Kirim tes"; it is not a business event and is never subscribed to.
const EventPing = "ping"

// Limits.
const (
	MaxActiveKeys       = 20
	MaxWebhooks         = 10
	MaxNameLen          = 80
	MaxDescriptionLen   = 200
	MaxURLLen           = 500
	DefaultRateLimit    = 120
	MinRateLimit        = 10
	MaxRateLimit        = 1200
	DefaultPage         = 50
	MaxPage             = 200
	MaxDeliveryAttempts = 8  // the delivery is dead after this many failed attempts
	AutoDisableAfter    = 20 // consecutive failed attempts that switch an endpoint off
)

// Option is a scope or event type with the label the admin shows.
type Option struct {
	Key   string
	Label string
}

// Scopes lists every scope in the order the admin shows them.
var Scopes = []Option{
	{ScopeCatalogRead, "Baca produk dan kategori"},
	{ScopeOrdersRead, "Baca transaksi"},
	{ScopeCustomersRead, "Baca pelanggan (termasuk nomor HP)"},
	{ScopeStockRead, "Baca stok"},
	{ScopeReportsRead, "Baca ringkasan penjualan harian"},
}

// EventTypes lists the events a webhook can subscribe to (docs/architecture/events.md section 3).
var EventTypes = []Option{
	{"order.paid", "Pesanan lunas"},
	{"order.voided", "Pesanan dibatalkan"},
	{"refund.created", "Refund dicatat"},
	{"stock.low", "Stok menipis"},
	{"receivable.created", "Kasbon dibuat"},
	{"shift.closed", "Shift ditutup"},
}

// ValidScope reports whether s is a known scope.
func ValidScope(s string) bool {
	for _, o := range Scopes {
		if o.Key == s {
			return true
		}
	}
	return false
}

// ValidEvent reports whether t is an event type a webhook may subscribe to.
func ValidEvent(t string) bool {
	for _, o := range EventTypes {
		if o.Key == t {
			return true
		}
	}
	return false
}

// Audit actions written to audit_log.
const (
	AuditKeyCreated      = "api_key.created"
	AuditKeyRevoked      = "api_key.revoked"
	AuditKeyRejected     = "api_key.rejected"
	AuditWebhookCreated  = "webhook.created"
	AuditWebhookUpdated  = "webhook.updated"
	AuditWebhookRotated  = "webhook.secret_rotated"
	AuditWebhookDisabled = "webhook.auto_disabled"
	AuditDeliveryResent  = "webhook.delivery_resent"
	AuditWebhookTestSent = "webhook.test_sent"
	TargetKey            = "api_key"
	TargetWebhook        = "webhook_endpoint"
	TargetDelivery       = "webhook_delivery"
	RejectedRevoked      = "revoked"
	RejectedScope        = "insufficient_scope"
)

// Problems. Codes are a contract: never rename.
var (
	ErrKeyInvalid            = apperr.New(apperr.KindUnauthenticated, "api_key_invalid", "Kunci API tidak sah").WithDetail("Kunci tidak dikenal atau sudah dicabut.")
	ErrInsufficientScope     = apperr.New(apperr.KindForbidden, "insufficient_scope", "Kunci ini tidak punya scope yang dibutuhkan")
	ErrKeyNotFound           = apperr.New(apperr.KindNotFound, "api_key_not_found", "Kunci API tidak ditemukan")
	ErrAlreadyRevoked        = apperr.New(apperr.KindConflict, "already_revoked", "Kunci sudah dicabut")
	ErrWebhookNotFound       = apperr.New(apperr.KindNotFound, "webhook_not_found", "Webhook tidak ditemukan")
	ErrDeliveryNotFound      = apperr.New(apperr.KindNotFound, "delivery_not_found", "Pengiriman tidak ditemukan")
	ErrWebhooksNotConfigured = apperr.New(apperr.KindUnavailable, "webhooks_not_configured", "Webhook belum dikonfigurasi di server (WEBHOOK_SECRET)")
	ErrLimitReached          = apperr.New(apperr.KindConflict, "limit_reached", "Batas jumlah tercapai")
	ErrScopeUnknown          = apperr.New(apperr.KindUnprocessable, "scope_unknown", "Scope tidak dikenal")
	ErrEventUnknown          = apperr.New(apperr.KindUnprocessable, "event_unknown", "Jenis kejadian tidak dikenal")
	ErrURLInvalid            = apperr.New(apperr.KindUnprocessable, "webhook_url_invalid", "Alamat webhook tidak bisa dipakai")
	ErrValidation            = apperr.New(apperr.KindUnprocessable, "validation_failed", "Isian tidak valid")
	ErrDeliveryPending       = apperr.New(apperr.KindConflict, "delivery_pending", "Pengiriman masih menunggu")
	ErrCursorBroken          = apperr.New(apperr.KindBadRequest, "cursor_invalid", "Kursor tidak valid")
)

// Actor is the member who acts in the admin.
type Actor struct {
	MembershipID uuid.UUID
	UserID       uuid.UUID
}

// Key is an API key as listed. The secret itself is never part of it.
type Key struct {
	ID              uuid.UUID
	Name            string
	Prefix          string
	Scopes          []string
	RateLimitPerMin int
	CreatedAt       time.Time
	LastUsedAt      *time.Time
	RevokedAt       *time.Time
}

// NewKey is the answer of creating a key: the only time Secret is known.
type NewKey struct {
	Key
	Secret string
}

// KeyInput creates a key. RateLimitPerMin 0 means DefaultRateLimit.
type KeyInput struct {
	Name            string
	Scopes          []string
	RateLimitPerMin int
}

// Webhook is an endpoint as listed. The secret is never part of it, only its last characters.
type Webhook struct {
	ID                  uuid.UUID
	URL                 string
	Description         string
	EventTypes          []string
	SecretHint          string
	Status              string
	DisabledReason      string
	ConsecutiveFailures int
	CreatedAt           time.Time
	UpdatedAt           time.Time
	DisabledAt          *time.Time
}

// NewWebhook is the answer of creating or rotating: the only time Secret is known.
type NewWebhook struct {
	Webhook
	Secret string
}

// WebhookInput creates an endpoint.
type WebhookInput struct {
	URL         string
	Description string
	EventTypes  []string
}

// WebhookPatch changes the fields that are set. Status is StatusActive or StatusDisabled.
type WebhookPatch struct {
	URL         *string
	Description *string
	EventTypes  *[]string
	Status      *string
}

// Attempt is one HTTP try of a delivery.
type Attempt struct {
	No         int
	StartedAt  time.Time
	DurationMs int
	StatusCode *int
	ErrorCode  string
}

// Delivery is one event for one endpoint with its retry state and its last attempts (newest first).
type Delivery struct {
	ID            uuid.UUID
	EndpointID    uuid.UUID
	EventID       uuid.UUID
	EventType     string
	Status        string
	Attempts      int
	NextAttemptAt time.Time
	LastStatus    *int
	LastError     string
	DeliveredAt   *time.Time
	CreatedAt     time.Time
	Recent        []Attempt
}

// DeliveryPage is one page of the delivery log, newest first.
type DeliveryPage struct {
	Items      []Delivery
	NextCursor *uuid.UUID
}

// Admin is what the owner does from Pengaturan > Integrasi. Every method acts on the business given.
type Admin interface {
	ListKeys(ctx context.Context, businessID uuid.UUID) ([]Key, error)
	CreateKey(ctx context.Context, businessID uuid.UUID, in KeyInput, by Actor) (NewKey, error)
	RevokeKey(ctx context.Context, businessID, id uuid.UUID, by Actor) (Key, error)

	ListWebhooks(ctx context.Context, businessID uuid.UUID) ([]Webhook, error)
	CreateWebhook(ctx context.Context, businessID uuid.UUID, in WebhookInput, by Actor) (NewWebhook, error)
	UpdateWebhook(ctx context.Context, businessID, id uuid.UUID, p WebhookPatch, by Actor) (Webhook, error)
	RotateSecret(ctx context.Context, businessID, id uuid.UUID, by Actor) (NewWebhook, error)
	SendTest(ctx context.Context, businessID, id uuid.UUID, by Actor) (Delivery, error)
	ListDeliveries(ctx context.Context, businessID, webhookID uuid.UUID, after *uuid.UUID, limit int) (DeliveryPage, error)
	ResendDelivery(ctx context.Context, businessID, id uuid.UUID, by Actor) (Delivery, error)
}

// Caller is who a valid API key is: the business comes from the key row, nothing else.
type Caller struct {
	KeyID      uuid.UUID
	BusinessID uuid.UUID
	Scopes     []string
	// Limit and Remaining describe the rate limit window of this request, for the response headers.
	Limit, Remaining int
}

// Has reports whether the key holds the scope.
func (c Caller) Has(scope string) bool {
	for _, s := range c.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// Authenticator resolves the key of a public API request. scope is the scope the operation needs.
type Authenticator interface {
	// Authenticate returns ErrKeyInvalid for an unknown or revoked key, ErrInsufficientScope when the key
	// lacks scope, and a 429 problem when the key is over its limit.
	// The caller's address (WithClientIP) throttles guesses: an address that sends many unknown keys is refused
	// with a 429 before any lookup.
	Authenticate(ctx context.Context, key, scope string) (Caller, error)
}

type clientIPKey struct{}

// WithClientIP carries the caller's address (already resolved behind the proxies) to Authenticate.
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey{}, ip)
}

// ClientIPFrom is the address set by WithClientIP, or "".
func ClientIPFrom(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey{}).(string)
	return ip
}
