// Package api is the public surface of the module fnb.qr_order (MOD-04 Pesan lewat QR): what the HTTP
// layer and the sync wiring may call. Spec: docs/specs/modules/fnb-qr-order.md.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Key is the module key in business_modules and in the frontend registry. It needs fnb.tables.
const Key = "fnb.qr_order"

// DependsOn is the module the QR order needs: the table the guest sits at.
const DependsOn = "fnb.tables"

// Permissions of the module (auth-and-roles.md section 4). The names are a contract.
const (
	PermManage  = "qrorder.manage"  // print and rotate QR, close ordering, settings (owner, manager)
	PermConfirm = "qrorder.confirm" // accept or reject a request at the till (every role)
	// PermAvailability is the quick "Habis" switch of a product on the QR menu (every role).
	PermAvailability = "qrorder.availability"
)

// Sync names: the entity a device pulls and the mutation it pushes.
const (
	EntityOrder     = "fnb_qr_order"
	MutationResolve = "fnb.qr_order.resolve"
)

// Decisions of the mutation fnb.qr_order.resolve.
const (
	DecisionAccept = "accept"
	DecisionReject = "reject"
)

// Status of a request.
const (
	StatusPending  = "pending"
	StatusAccepted = "accepted"
	StatusRejected = "rejected"
)

// Pay modes of the module (fnb_qr_settings.pay_mode, fnb_qr_orders.pay_mode): the guest pays at the till
// later, or by QRIS on the phone now (PAR-11).
const (
	PayLater = "later"
	PayNow   = "now"
)

// Payment status of a request (fnb_qr_orders.payment_status).
const (
	PaymentNone     = "none"     // pay at the till
	PaymentAwaiting = "awaiting" // QRIS asked, not paid yet; the till does not see the request
	PaymentPaid     = "paid"     // the provider captured exactly the total
)

// TokenTTLHours are the allowed lifetimes of a QR token in hours (Kasir Pintar: 3, 6, 12, 24); 0 is no limit.
var TokenTTLHours = []int{0, 3, 6, 12, 24}

// Limits (docs/specs/modules/fnb-qr-order.md "Batas").
const (
	TokenLen        = 22 // base64url of 16 random bytes
	MaxLines        = 30
	MaxQtyPerLine   = 20
	MaxQtyTotal     = 60
	MaxModifiers    = 20
	MaxLineNote     = 100
	MaxOrderNote    = 200
	MaxCustomerName = 40
	MaxRejectReason = 200
	// MaxPendingPerTable is how many requests of one table may wait for the cashier at once.
	MaxPendingPerTable = 5
	// PendingWindow is how long a waiting request counts: older ones are stale and the till hides them.
	PendingWindow = 2 * time.Hour
)

// Problem codes. They never change once released.
var (
	ErrNotActive     = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNotFound      = apperr.New(apperr.KindNotFound, "qr_not_found", "Kode QR tidak dikenal")
	ErrOrderNotFound = apperr.New(apperr.KindNotFound, "qr_order_not_found", "Pesanan tidak ditemukan")
	ErrClosed        = apperr.New(apperr.KindConflict, "qr_closed", "Pemesanan lewat QR sedang ditutup")
	ErrPendingLimit  = apperr.New(apperr.KindConflict, "qr_pending_limit", "Pesanan sebelumnya belum dikonfirmasi")
	ErrInvalid       = apperr.New(apperr.KindUnprocessable, "invalid_payload", "Isi tidak valid")
	ErrInvalidChoice = apperr.New(apperr.KindUnprocessable, "invalid_selection", "Pilihan tidak valid")
	ErrUnknownItem   = apperr.New(apperr.KindUnprocessable, "unknown_item", "Menu tidak dikenal")
	ErrTableNotFound = apperr.New(apperr.KindNotFound, "table_not_found", "Meja tidak ditemukan")
	// ErrExpired: the token lived longer than token_ttl_hours. It says nothing about the business.
	ErrExpired = apperr.New(apperr.KindNotFound, "qr_expired", "QR kedaluwarsa")
	// ErrPayUnavailable: pay_mode "now" needs a payment provider and an active QRIS method.
	ErrPayUnavailable  = apperr.New(apperr.KindConflict, "pay_now_unavailable", "Bayar sekarang belum bisa dipakai")
	ErrProductNotFound = apperr.New(apperr.KindNotFound, "product_not_found", "Produk tidak ditemukan")
	ErrInvalidSetting  = apperr.New(apperr.KindUnprocessable, "invalid_payload", "Pengaturan tidak valid")
)

// Rejection codes of the mutation fnb.qr_order.resolve (the device keeps a rejected one for review).
const (
	RejectInvalidPayload = "invalid_payload"
	RejectModuleOff      = "module_not_active"
	RejectUnknownActor   = "unknown_actor"
	RejectNotAllowed     = "forbidden"
	RejectUnknownRequest = "unknown_qr_order"
	RejectWrongScope     = "wrong_scope"
	RejectUnknownOrder   = "unknown_order"
	// RejectBillMismatch: a paid request must become the bill whose id the server fixed (bill_id).
	RejectBillMismatch = "bill_mismatch"
	// RejectNotPaid: accepting a pay-now request before the provider captured the money.
	RejectNotPaid = "not_paid"
	// RejectAlreadyPaid: rejecting a pay-now request whose guest is paying or has paid; the money would have no refund path.
	RejectAlreadyPaid = "already_paid"
)

// ReviewDoubleAccept is the needs_review code when two tablets accepted the same request: each made a
// bill, the first decision stands and the owner sees the second one.
const ReviewDoubleAccept = "qr_order_double_accept"

// ---- public side (no sign-in; the token in the QR is the only key) ----

// NewLine is one line of a guest's order. Prices are never sent: the server reads them.
type NewLine struct {
	VariantID   uuid.UUID
	Qty         int
	ModifierIDs []uuid.UUID
	Note        string
}

// NewOrder is what a guest submits. ID is made by the guest's browser (UUIDv7): sending the same one
// twice (a double tap, a retry) is one request.
type NewOrder struct {
	ID           uuid.UUID
	CustomerName string
	Note         string
	Lines        []NewLine
}

// MenuOption is one modifier option shown to the guest.
type MenuOption struct {
	ID         uuid.UUID
	Name       string
	PriceDelta int64
}

// MenuGroup is a group of options a product asks (min_select 1 or more means required).
type MenuGroup struct {
	ID        uuid.UUID
	Name      string
	MinSelect int
	MaxSelect int
	Options   []MenuOption
}

// MenuVariant is one sellable size or kind of a product.
type MenuVariant struct {
	ID    uuid.UUID
	Name  string
	Price int64
}

// MenuProduct is a product with what a guest picks. No cost, no stock, no sku.
type MenuProduct struct {
	ID         uuid.UUID
	Name       string
	CategoryID *uuid.UUID
	Variants   []MenuVariant
	Groups     []MenuGroup
}

// MenuCategory groups products on the page.
type MenuCategory struct {
	ID   uuid.UUID
	Name string
}

// Menu is what the public page needs: the place, whether ordering is open and the catalog.
type Menu struct {
	BusinessName string
	OutletName   string
	TableName    string
	Accepting    bool
	PayMode      string // PayLater or PayNow
	Categories   []MenuCategory
	Products     []MenuProduct
}

// Placed is the answer to a submitted order: what the server computed and what happens next.
type Placed struct {
	ID        uuid.UUID
	Status    string
	Subtotal  int64
	TableName string
	Lines     []PlacedLine
	CreatedAt time.Time
	Reason    string // why it was rejected, when it was
	// Payment is set for a pay-now request only.
	Payment *Payment
}

// Payment is the QRIS side of a pay-now request, as the guest's page shows it.
type Payment struct {
	Status                              string // PaymentAwaiting or PaymentPaid
	ServiceCharge, Tax, Rounding, Total int64
	QRPayload                           string // empty once paid
	ExpiresAt                           *time.Time
	Simulator                           bool // the page may offer "simulasi bayar" (mock provider)
}

// PlacedLine is a line as the server priced it.
type PlacedLine struct {
	Name      string
	Variant   string
	Qty       int
	Modifiers []string
	Note      string
	Amount    int64
}

// Public is the guest side of the module. A token that is unknown, rotated away or of an archived table
// is ErrNotFound; a module that is off looks the same (nothing about the business leaks).
type Public interface {
	Menu(ctx context.Context, token string) (Menu, error)
	// Submit prices the order from the catalog and stores it as a request waiting for the cashier.
	// ErrClosed while ordering is switched off, ErrPendingLimit when the table has too many waiting.
	Submit(ctx context.Context, token string, in NewOrder) (Placed, error)
	// Status of a request of this table, for the "menunggu konfirmasi" screen.
	Status(ctx context.Context, token string, id uuid.UUID) (Placed, error)
	// SimulatePay is the mock provider's "bayar" button (dev and staging): ErrSimulatorOff-like not found when off.
	SimulatePay(ctx context.Context, token string, id uuid.UUID) (Placed, error)
}

// ---- admin side ----

// TableQR is a table with the token of its QR and how many requests wait.
type TableQR struct {
	TableID   uuid.UUID
	OutletID  uuid.UUID
	Name      string
	AreaName  *string
	Token     string
	RotatedAt time.Time
	Pending   int
	// ExpiresAt is when the token stops working (nil: no limit); Expired says it already has.
	ExpiresAt *time.Time
	Expired   bool
}

// Settings are the switches of the module (Kasir Pintar "QR Order": masa aktif, bayar nanti atau sekarang, menu per kategori).
type Settings struct {
	Accepting      bool
	TokenTTLHours  int // 0: no limit
	PayMode        string
	CategoryFilter bool
	CategoryIDs    []uuid.UUID
}

// SettingsPatch changes only what is set.
type SettingsPatch struct {
	Accepting      *bool
	TokenTTLHours  *int
	PayMode        *string
	CategoryFilter *bool
	CategoryIDs    *[]uuid.UUID
}

// AdminCategory and AdminProduct fill the settings page: the choice of categories and the "Habis" switches.
type AdminCategory struct {
	ID   uuid.UUID
	Name string
}

type AdminProduct struct {
	ID         uuid.UUID
	Name       string
	CategoryID *uuid.UUID
	SoldOut    bool
}

// Overview is the admin page: the settings, the menu switches and the tables.
type Overview struct {
	Settings Settings
	// PayNowAvailable: a payment provider is on and a QRIS method is active, so pay_mode "now" can be chosen.
	PayNowAvailable bool
	Categories      []AdminCategory
	Products        []AdminProduct
	Tables          []TableQR
}

// Admin is the management side of the module.
type Admin interface {
	// Overview lists the tables of the outlets (nil: all, from auth.OutletScope.Filter) and makes the
	// token of a table that has none yet (no setup step: the first look creates them).
	Overview(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID) (Overview, error)
	SetAccepting(ctx context.Context, businessID uuid.UUID, accepting bool) error
	// UpdateSettings applies the patch. ErrPayUnavailable for pay_mode "now" without a provider.
	UpdateSettings(ctx context.Context, businessID uuid.UUID, patch SettingsPatch) error
	// SetAvailable marks a product "Habis" for the QR menu (false) or back (true). The caller holds PermAvailability.
	SetAvailable(ctx context.Context, businessID, actorID, productID uuid.UUID, available bool) error
	// Rotate gives the table a new token; the printed QR with the old one stops working at once.
	Rotate(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, tableID uuid.UUID) (TableQR, error)
}

// ---- kiosk (PKG-02, docs/specs/device-roles.md "Kios") ----

// Kiosk orders land in the same inbox as QR orders, so the cashier accepts them with the same tap.
const (
	// SourceQR and SourceKiosk are fnb_qr_orders.source.
	SourceQR    = "qr"
	SourceKiosk = "kiosk"
	// MaxKioskLabel is the longest number a kiosk shows its customer (K3-005).
	MaxKioskLabel = 20
	// MaxPendingPerKiosk is how many orders of one kiosk may wait for the cashier at once.
	MaxPendingPerKiosk = 20
)

// Rejection code of a kiosk order that waits too long for the cashier.
const RejectKioskPendingLimit = "kiosk_pending_limit"

// MaxKioskPerMinute is how many orders one kiosk may send in a minute: a person at a kiosk needs seconds per order,
// so a flood is a bot or a broken device. Past it the order is refused (kiosk_rate_limited) and the kiosk says wait.
const MaxKioskPerMinute = 5

// RejectKioskRateLimited: too many orders from one kiosk in a minute.
const RejectKioskRateLimited = "kiosk_rate_limited"
