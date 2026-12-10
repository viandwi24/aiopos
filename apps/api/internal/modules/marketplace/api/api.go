// Package api is the public surface of the module sales.marketplace (MOD-11 Marketplace): what the HTTP layer
// and the wiring may call. Everything else of the module stays internal (module-system.md section 5).
package api

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/modules/marketplace/provider"
	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "sales.marketplace"

// PermManage is the one permission of the module (auth-and-roles.md section 4). The name is a contract.
const PermManage = "marketplace.manage"

// Events the module announces (docs/architecture/events.md section 7) and the one it reacts to.
const (
	EventOrderReceived  = "marketplace.order_received"
	EventOrderCancelled = "marketplace.order_cancelled"
	EventStockMovement  = "stock.movement_recorded"
)

// Limits (docs/specs/modules/sales-marketplace.md).
const (
	MaxNameLen      = 60
	MaxRefLen       = 100
	MaxTitleLen     = 200
	MaxBuffer       = 1_000_000
	MaxFeeBP        = 10_000
	MaxShops        = 20
	MaxListings     = 5_000
	ImportLimit     = 50
	MaxPushLogLimit = 50
)

// Order statuses and listing push statuses.
const (
	OrderActive    = "active"
	OrderCancelled = "cancelled"
	PushNever      = "never"
	PushOK         = "ok"
	PushFailed     = "failed"
)

// Problem codes. They never change once released.
var (
	ErrNotActive    = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrInvalid      = apperr.New(apperr.KindUnprocessable, "marketplace_invalid", "Isian marketplace tidak valid")
	ErrShopNotFound = apperr.New(apperr.KindNotFound, "shop_not_found", "Toko tidak ditemukan")
	ErrListingNF    = apperr.New(apperr.KindNotFound, "listing_not_found", "Listing tidak ditemukan")
	ErrVariantTaken = apperr.New(apperr.KindConflict, "variant_already_mapped", "Produk itu sudah terhubung ke listing lain di toko ini")
	ErrProviderOff  = apperr.New(apperr.KindNotFound, "provider_off", "Penyedia marketplace tidak menyala")
	ErrSignature    = apperr.New(apperr.KindUnauthenticated, "invalid_signature", "Tanda tangan tidak sah")
	ErrUnknownShop  = apperr.New(apperr.KindNotFound, "unknown_shop", "Toko tidak dikenal")
	// ErrOrderNotSeen answers a cancellation that arrived before its order; the provider is expected to retry.
	ErrOrderNotSeen = apperr.New(apperr.KindUnavailable, "order_not_seen", "Pesanan belum diterima; coba lagi")
)

// Actor is who acts in the admin (for the audit log).
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Shop is one connected marketplace shop. BufferQty is the safety buffer in whole units: the quantity pushed is
// the on-hand stock minus it (never below zero). FeeBP is the owner's own estimate of the marketplace fee.
type Shop struct {
	ID           uuid.UUID
	ProviderCode string
	Name         string
	ShopRef      string
	ConnectCode  *string // proves the shop is the owner's: the provider's notifications must carry it
	OutletID     uuid.UUID
	OutletName   string
	BufferQty    int
	FeeBP        int
	Archived     bool
	ListingCount int
	MappedCount  int
	FailedCount  int
}

// ShopInput connects a shop. ID is a UUIDv7 made by the client; ShopRef empty lets the server make one for the
// mock provider.
type ShopInput struct {
	ID           uuid.UUID
	ProviderCode string
	Name         string
	ShopRef      string
	OutletID     uuid.UUID
	BufferQty    int
	FeeBP        int
}

// ShopPatch changes a shop; nil leaves a field.
type ShopPatch struct {
	Name      *string
	OutletID  *uuid.UUID
	BufferQty *int
	FeeBP     *int
	Archived  *bool
}

// Listing is one product listing of a shop with its mapping and last sync status.
type Listing struct {
	ID          uuid.UUID
	ShopID      uuid.UUID
	ListingRef  string
	Title       string
	SKU         *string
	Variant     *VariantRef // nil: not mapped yet
	Suggestion  *VariantRef // an unmapped listing whose SKU equals one free variant's SKU
	SyncEnabled bool
	PushStatus  string // never, ok, failed
	LastQty     *int
	LastPushAt  *time.Time
	LastError   *string
	Pending     bool // a push waits in the queue
	Dead        bool // the queue gave up after too many failures; a manual push tries again
	Attempts    int
}

// VariantRef is a catalog variant as the mapping shows it.
type VariantRef struct {
	ID          uuid.UUID
	ProductName string
	VariantName string
	SKU         string
	TrackStock  bool
}

// ListingInput adds a listing by hand (the shop's own id of it, a title and, if known, the seller SKU).
type ListingInput struct {
	ID         uuid.UUID
	ListingRef string
	Title      string
	SKU        string
}

// PushLogEntry is one push attempt (append only).
type PushLogEntry struct {
	ID             uuid.UUID
	IdempotencyKey string
	Qty            int
	Status         string // ok, failed, skipped
	Attempt        int
	Error          *string
	At             time.Time
}

// OrderLine is one line of a marketplace order. StockApplied: a stock movement was written for it.
type OrderLine struct {
	ID           uuid.UUID
	ListingRef   string
	Name         string
	SKU          *string
	VariantID    *uuid.UUID
	Qty          int
	UnitPrice    int64
	StockApplied bool
}

// Order is a marketplace order as recorded (never a POS order).
type Order struct {
	ID            uuid.UUID
	ShopID        uuid.UUID
	ShopName      string
	OutletID      uuid.UUID
	ExternalRef   string
	Status        string
	CustomerName  *string
	Note          *string
	Total         int64
	FeeBP         int
	FeeEstimate   int64
	UnmappedLines int
	OrderedAt     time.Time
	CancelledAt   *time.Time
	Lines         []OrderLine
}

// OrderQuery filters the order list. Outlets nil: all.
type OrderQuery struct {
	ShopID  *uuid.UUID
	Status  string
	Outlets []uuid.UUID
	Cursor  string
	Limit   int
}

// ReportRow is one shop of "Penjualan per kanal". FeeEstimate comes from the owner's own percent.
type ReportRow struct {
	ShopID         uuid.UUID
	ShopName       string
	OrderCount     int64
	Gross          int64
	CancelledCount int64
	CancelledTotal int64
	FeeEstimate    int64
	Net            int64
}

// Report is the marketplace sales of a range of local days.
type Report struct {
	From, To string
	Timezone string
	Rows     []ReportRow
	Totals   ReportRow
}

// ImportResult says what "Tarik daftar produk" did.
type ImportResult struct {
	Added  int
	Mapped int
}

// SimulatedEvent is what the dev simulator sends: a new order or the cancellation of one.
type (
	SimulatedEvent = provider.Simulated
	SimulatedLine  = provider.Line
)

// Service is the management side of the module (admin) and the webhook intake.
type Service interface {
	Shops(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]Shop, error)
	// ConnectShop adds a shop; the same id again returns the one that exists.
	ConnectShop(ctx context.Context, businessID uuid.UUID, in ShopInput, by Actor) (Shop, error)
	UpdateShop(ctx context.Context, businessID, id uuid.UUID, p ShopPatch, by Actor) (Shop, error)

	// ListingShop is the shop of a listing, so a caller limited to some outlets can be checked against the shop.
	ListingShop(ctx context.Context, businessID, listingID uuid.UUID) (uuid.UUID, error)
	Listings(ctx context.Context, businessID, shopID uuid.UUID) ([]Listing, error)
	AddListing(ctx context.Context, businessID, shopID uuid.UUID, in ListingInput) (Listing, error)
	// ImportListings is the mock's "pull my products": it makes listings from the business's own tracked variants.
	ImportListings(ctx context.Context, businessID, shopID uuid.UUID) (ImportResult, error)
	// MapListing links a listing to a variant (nil unlinks) and queues a push.
	MapListing(ctx context.Context, businessID, listingID uuid.UUID, variantID *uuid.UUID) (Listing, error)
	// AutoMap maps every unmapped listing whose SKU equals exactly one free variant's SKU; returns how many.
	AutoMap(ctx context.Context, businessID, shopID uuid.UUID) (int, error)
	SetSync(ctx context.Context, businessID, listingID uuid.UUID, enabled bool) (Listing, error)
	// PushNow queues a push of the listing at once, whatever the last pushed quantity was.
	PushNow(ctx context.Context, businessID, listingID uuid.UUID) (Listing, error)
	PushLog(ctx context.Context, businessID, listingID uuid.UUID, limit int) ([]PushLogEntry, error)
	Variants(ctx context.Context, businessID uuid.UUID, search string) ([]VariantRef, error)

	Orders(ctx context.Context, businessID uuid.UUID, q OrderQuery) ([]Order, string, error)
	Report(ctx context.Context, businessID uuid.UUID, from, to string, outlets []uuid.UUID) (Report, error)

	// HandleWebhook verifies and records an incoming notification; a resend of the same event is a no-op.
	HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error
	// Simulate signs a mock notification for the shop and handles it through the same path; ErrProviderOff
	// unless the mock runs.
	Simulate(ctx context.Context, businessID, shopID uuid.UUID, in SimulatedEvent) (eventID string, err error)
}
