// Package api is the public surface of the module sales.online_orders (MOD-06 Pesanan online): what the HTTP
// layer and the sync wiring may call. Everything else of the module stays internal (module-system.md section 5).
package api

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"pos/api/internal/modules/onlineorders/provider"
	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "sales.online_orders"

// Permissions of the module (auth-and-roles.md section 4). The names are a contract.
const (
	PermManage = "online.manage"
	PermAccept = "online.accept"
)

// Sync names: the entities a device pulls and the mutations it pushes.
const (
	EntityChannel  = "online_channel"
	EntityInbound  = "online_inbound"
	MutationTag    = "online.orders.tag"
	MutationDecide = "online.orders.decide"
)

// Limits (docs/specs/modules/sales-online-orders.md).
const (
	MaxNameLen     = 40
	MaxRefLen      = 100
	MaxPriceBatch  = 500
	MaxPrice       = 2_000_000_000
	MaxCommission  = 10_000
	MaxChannels    = 50
	DecideAccepted = "accepted"
	DecideRejected = "rejected"
	SourceManual   = "manual"
	SourceInbound  = "inbound"
)

// Problem codes. They never change once released.
var (
	ErrNotActive     = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNameTaken     = apperr.New(apperr.KindConflict, "channel_name_taken", "Nama kanal sudah dipakai")
	ErrChannelNotFnd = apperr.New(apperr.KindNotFound, "channel_not_found", "Kanal tidak ditemukan")
	ErrInvalid       = apperr.New(apperr.KindUnprocessable, "online_invalid", "Isian pesanan online tidak valid")
	ErrProviderOff   = apperr.New(apperr.KindNotFound, "provider_off", "Penyedia pesanan online tidak menyala")
	ErrSignature     = apperr.New(apperr.KindUnauthenticated, "invalid_signature", "Tanda tangan tidak sah")
	ErrUnknownStore  = apperr.New(apperr.KindNotFound, "unknown_store", "Toko tidak dikenal")
)

// Rejection and review codes of the device mutations (the device keeps a rejected one for review).
const (
	RejectInvalidPayload  = "invalid_payload"
	RejectModuleOff       = "module_not_active"
	RejectUnknownActor    = "unknown_actor"
	RejectNotAllowed      = "forbidden"
	RejectUnknownOrder    = "unknown_order"
	RejectWrongScope      = "wrong_scope"
	RejectUnknownChannel  = "unknown_channel"
	RejectAlreadyTagged   = "already_tagged"
	RejectUnknownInbound  = "unknown_inbound"
	RejectOrderVoided     = "order_voided"
	ReviewInboundMismatch = "inbound_mismatch" // accepted, but the order carries another channel
	ReviewAlreadyDecided  = "already_decided"
)

// Channel is one sales channel of a business ("GoFood").
type Channel struct {
	ID                uuid.UUID
	Name              string
	CommissionBP      int
	PaymentMethodCode *string
	ProviderCode      *string
	ProviderStoreRef  *string
	// ProviderConnectCode proves the store is the owner's: the provider's notifications must carry it. Derived by the
	// service, shown to online.manage only, never sent to devices. Nil when no provider is connected.
	ProviderConnectCode *string
	InboundOutletID     *uuid.UUID
	Sort                int
	Archived            bool
	PriceCount          int
}

// ChannelInput creates a channel. ID is a UUIDv7 made by the client.
type ChannelInput struct {
	ID                uuid.UUID
	Name              string
	CommissionBP      int
	PaymentMethodCode *string
	Sort              int
}

// ChannelPatch changes a channel; nil leaves a field. The Set* flags say a nil pointer clears the field.
type ChannelPatch struct {
	Name              *string
	CommissionBP      *int
	PaymentMethodCode *string
	SetPaymentMethod  bool
	ProviderCode      *string
	ProviderStoreRef  *string
	SetProvider       bool
	InboundOutletID   *uuid.UUID
	SetInboundOutlet  bool
	Sort              *int
	Archived          *bool
}

// Price is the price of one variant on one channel. A nil Price in a PriceInput removes it.
type Price struct {
	VariantID uuid.UUID
	Price     int64
}

// PriceInput is one entry of a price update; nil Price removes the channel price of the variant.
type PriceInput struct {
	VariantID uuid.UUID
	Price     *int64
}

// ReportRow is one channel of the sales report; Commission is an estimate from the owner's own rate.
type ReportRow struct {
	ChannelID          uuid.UUID
	ChannelName        string
	OrderCount         int64
	Gross              int64
	Refunds            int64
	CommissionEstimate int64
	Net                int64
}

// Report is "Penjualan per kanal" for a range of local days.
type Report struct {
	From, To string
	Timezone string
	Rows     []ReportRow
	Totals   ReportRow
}

// Service is the management side of the module (admin) and the webhook intake.
type Service interface {
	// Channels lists channels (archived ones too when includeArchived). ErrNotActive when the module is off.
	Channels(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]Channel, error)
	// CreateChannel adds a channel; the same id and name again returns the one that exists.
	CreateChannel(ctx context.Context, businessID uuid.UUID, in ChannelInput) (Channel, error)
	// CreateDefaults adds the default channels that do not exist yet (by name); never replaces one.
	CreateDefaults(ctx context.Context, businessID uuid.UUID) ([]Channel, error)
	UpdateChannel(ctx context.Context, businessID, id uuid.UUID, p ChannelPatch) (Channel, error)
	Prices(ctx context.Context, businessID, channelID uuid.UUID) ([]Price, error)
	// SetPrices applies the entries in one transaction (nil Price removes) and returns the new list.
	SetPrices(ctx context.Context, businessID, channelID uuid.UUID, items []PriceInput) ([]Price, error)
	// Report sums the channel sales of local days from..to (YYYY-MM-DD, both included). outlets nil: all.
	Report(ctx context.Context, businessID uuid.UUID, from, to string, outlets []uuid.UUID) (Report, error)
	// HandleWebhook verifies and stores an incoming order of a provider; a resend of the same event is a no-op.
	HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error
	// Simulate makes a signed mock notification from in and handles it; ErrProviderOff unless the mock runs.
	Simulate(ctx context.Context, businessID, channelID uuid.UUID, in SimulatedOrder) (eventID string, err error)
}

// SimulatedOrder and SimulatedLine are what the dev simulator sends, re-exported so handlers need not import provider.
type (
	SimulatedOrder = provider.Simulated
	SimulatedLine  = provider.Line
)

// DefaultChannelNames are the names "Pakai kanal bawaan" creates (docs/specs/modules/sales-online-orders.md).
// The owner can rename or archive every one; none is special to the code.
var DefaultChannelNames = []string{"GoFood", "GrabFood", "ShopeeFood", "Lainnya"}
