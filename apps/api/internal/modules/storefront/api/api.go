// Package api is the public surface of the module sales.storefront (PAR-18 Toko online): what the HTTP layer and the
// sync wiring may call. Spec: docs/specs/modules/sales-storefront.md.
package api

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "sales.storefront"

// Permissions of the module (auth-and-roles.md section 4). The names are a contract.
const (
	PermManage = "storefront.manage" // shop settings, catalog, rates, links, orders and their status (owner, manager)
	PermLink   = "storefront.link"   // a cashier makes the open bill of a confirmed online order (every role)
)

// Sync names: the entity a device pulls and the mutation it pushes.
const (
	EntityOrder  = "storefront_order"
	MutationLink = "storefront.order.link"
)

// Order statuses (storefront_orders.status).
const (
	StatusAwaitingPayment = "awaiting_payment"
	StatusConfirmed       = "confirmed"
	StatusProcessing      = "processing"
	StatusShipped         = "shipped"
	StatusDelivered       = "delivered"
	StatusCompleted       = "completed"
	StatusCancelled       = "cancelled"
	StatusReturned        = "returned"
)

// Fulfillment of an order.
const (
	FulfillPickup     = "pickup"      // the buyer collects at the shop
	FulfillCourier    = "courier"     // a courier of the provider (the mock courier)
	FulfillOwnCourier = "own_courier" // the owner's own courier, fee from the owner's city table
)

// Payment methods and payment status of an order.
const (
	PayQRIS     = "qris"
	PayTransfer = "transfer"
	PayCOD      = "cod"

	PaymentUnpaid   = "unpaid"
	PaymentAwaiting = "awaiting" // QRIS asked, not paid yet
	PaymentPaid     = "paid"
	PaymentFailed   = "failed"
)

// Actions the owner takes on an order (POST /storefront/orders/{id}/actions).
const (
	ActionConfirm     = "confirm"      // cod and pickup: accept the order; transfer: payment seen and accepted (proof_note)
	ActionMarkPaid    = "mark_paid"    // a cod or pickup order was paid in cash or by transfer afterwards
	ActionProcess     = "process"      // being prepared
	ActionShip        = "ship"         // handed to the courier (provider: booked; own courier: tracking_no)
	ActionDeliver     = "deliver"      // arrived or collected
	ActionComplete    = "complete"     // finished
	ActionCancel      = "cancel"       // not before the bill at the till is closed (see ErrLinked)
	ActionReturn      = "return"       // came back after being shipped
	ActionSetTracking = "set_tracking" // own courier: type or change the receipt number
)

// Link kinds of the link page.
const (
	LinkStore  = "store"
	LinkSocial = "social"
	LinkCustom = "custom"
)

// Shipment statuses.
const (
	ShipCreated   = "created"
	ShipPickedUp  = "picked_up"
	ShipInTransit = "in_transit"
	ShipDelivered = "delivered"
	ShipFailed    = "failed"
)

// Limits (docs/specs/modules/sales-storefront.md "Batas").
const (
	MaxLines         = 30
	MaxQtyPerLine    = 99
	MaxQtyTotal      = 300
	MaxNote          = 200
	MaxName          = 80
	MaxAddress       = 300
	MaxCity          = 60
	MaxLinks         = 30
	TokenLen         = 22 // base64url of 16 random bytes, made by the buyer's browser
	MaxSubtotal      = 1_000_000_000
	PaymentWindow    = 2 * time.Hour  // a QRIS order that was not paid by then is ended
	HoldWindow       = 48 * time.Hour // stock held for a cash on delivery or transfer order nobody confirmed; then it is free again
	RetentionAfter   = 90 * 24 * time.Hour
	MaxRates         = 500
	MaxListedPerPage = 100
)

// Problem codes. They never change once released.
var (
	ErrNotActive     = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrShopNotFound  = apperr.New(apperr.KindNotFound, "store_not_found", "Toko tidak ditemukan")
	ErrOrderNotFound = apperr.New(apperr.KindNotFound, "store_order_not_found", "Pesanan tidak ditemukan")
	ErrClosed        = apperr.New(apperr.KindConflict, "store_closed", "Toko sedang tutup")
	ErrInvalid       = apperr.New(apperr.KindUnprocessable, "invalid_payload", "Isi tidak valid")
	ErrUnknownItem   = apperr.New(apperr.KindUnprocessable, "unknown_item", "Produk tidak tersedia")
	ErrSoldOut       = apperr.New(apperr.KindUnprocessable, "sold_out", "Stok produk tidak cukup")
	ErrMethodOff     = apperr.New(apperr.KindUnprocessable, "method_unavailable", "Cara bayar atau cara kirim ini tidak tersedia")
	ErrNoRate        = apperr.New(apperr.KindUnprocessable, "no_shipping_rate", "Pengiriman ke kota ini belum tersedia")
	ErrSlugTaken     = apperr.New(apperr.KindConflict, "slug_taken", "Alamat toko sudah dipakai")
	ErrSlugInvalid   = apperr.New(apperr.KindUnprocessable, "invalid_slug", "Alamat toko harus 3 sampai 40 huruf kecil, angka, atau tanda hubung")
	ErrNoSettings    = apperr.New(apperr.KindConflict, "store_not_set_up", "Toko belum diatur")
	ErrTransition    = apperr.New(apperr.KindConflict, "invalid_transition", "Status pesanan tidak bisa diubah begitu")
	ErrLinked        = apperr.New(apperr.KindConflict, "order_linked", "Pesanan sudah menjadi tagihan di kasir; batalkan tagihannya di kasir")
	ErrTokenTaken    = apperr.New(apperr.KindConflict, "token_taken", "Kode pelacakan sudah dipakai pesanan lain, buat pesanan lagi")
	ErrQRISHeld      = apperr.New(apperr.KindConflict, "qris_paid_no_cancel", "Pesanan QRIS yang sudah dibayar atau sedang dibayar tidak bisa dibatalkan di sini; kembalikan dananya lewat penyedia pembayaran lalu catat")
	ErrNotPaid       = apperr.New(apperr.KindConflict, "not_paid", "Pesanan belum dibayar")
	ErrPayUnavail    = apperr.New(apperr.KindUnavailable, "payment_provider_unavailable", "QRIS belum bisa dipakai")
	ErrProviderOff   = apperr.New(apperr.KindNotFound, "not_found", "Penyedia kurir tidak aktif")
	ErrSignature     = apperr.New(apperr.KindUnauthenticated, "invalid_signature", "Tanda tangan notifikasi tidak valid")
	ErrUnknownShip   = apperr.New(apperr.KindNotFound, "shipment_not_found", "Pengiriman tidak ditemukan")
	ErrNotFound      = apperr.New(apperr.KindNotFound, "not_found", "Tidak ditemukan")
	ErrLimit         = apperr.New(apperr.KindConflict, "limit_reached", "Batas tercapai")
	ErrBadPoint      = apperr.New(apperr.KindUnprocessable, "invalid_map_point", "Titik peta tidak valid")
)

// Rejection codes of the mutation storefront.order.link (the device keeps a rejected one for review).
const (
	RejectInvalidPayload = "invalid_payload"
	RejectModuleOff      = "module_not_active"
	RejectUnknownActor   = "unknown_actor"
	RejectNotAllowed     = "forbidden"
	RejectUnknownOrder   = "unknown_storefront_order"
	RejectWrongScope     = "wrong_scope"
	RejectUnknownBill    = "unknown_order"
	RejectBillMismatch   = "bill_mismatch"
	RejectNotConfirmed   = "not_confirmed"
)

// ---- public side (no sign-in) ----

// Variant is one sellable size or kind of a product.
type Variant struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Price   int64     `json:"price"`
	InStock bool      `json:"in_stock"`
}

// Product is a listed product as a buyer sees it. No cost, no stock count, no sku.
type Product struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	CategoryID  *uuid.UUID `json:"category_id"`
	Description string     `json:"description"`
	WeightG     int        `json:"weight_g"`
	// PhotoURL is the path of the thumbnail (/v1/public/store/{slug}/photo/{product_id}); empty without a photo.
	PhotoURL string    `json:"photo_url,omitempty"`
	Variants []Variant `json:"variants"`
}

// Category groups products on the page.
type Category struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Methods are what a buyer may choose at checkout.
type Methods struct {
	PayQRIS       bool   `json:"pay_qris"`
	PayTransfer   bool   `json:"pay_transfer"`
	PayCOD        bool   `json:"pay_cod"`
	TransferInfo  string `json:"transfer_info"`
	ShipPickup    bool   `json:"ship_pickup"`
	ShipCourier   bool   `json:"ship_courier"`
	ShipOwn       bool   `json:"ship_own"`
	OwnCities     []City `json:"own_cities"`
	CourierSample bool   `json:"courier_sample"` // the courier fees are examples of the test mode
}

// City is a destination of the owner's own courier with its fee.
type City struct {
	Name    string `json:"name"`
	Fee     int64  `json:"fee"`
	ETADays *int   `json:"eta_days"`
}

// Shop is what the public page needs: the place, whether ordering is open and the catalog.
type Shop struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Tagline     string `json:"tagline"`
	Description string `json:"description"`
	OpensText   string `json:"opens_text"`
	// Address is the address of the shop's outlet; Latitude and Longitude are the owner's map point (both or neither).
	Address    string     `json:"address"`
	Latitude   *float64   `json:"latitude"`
	Longitude  *float64   `json:"longitude"`
	Accepting  bool       `json:"accepting"`
	Methods    Methods    `json:"methods"`
	Categories []Category `json:"categories"`
	Products   []Product  `json:"products"`
}

// LinkItem is one link of the link page.
type LinkItem struct {
	ID    uuid.UUID `json:"id"`
	Kind  string    `json:"kind"`
	Label string    `json:"label"`
	URL   string    `json:"url"`
}

// LinkPage is the public link page ("halaman tautan").
type LinkPage struct {
	Slug  string     `json:"slug"`
	Title string     `json:"title"`
	Bio   string     `json:"bio"`
	Shop  bool       `json:"shop"` // the shop itself is open: the page shows the shop button
	Links []LinkItem `json:"links"`
}

// QuoteLine is what a buyer picks. Prices are never sent: the server reads them.
type QuoteLine struct {
	VariantID uuid.UUID
	Qty       int
}

// QuoteInput asks for a total. City matters for a courier fulfillment.
type QuoteInput struct {
	Lines       []QuoteLine
	Fulfillment string
	City        string
	// Service is the choice among the options of a quote ("" picks the cheapest).
	Service string
}

// ShippingOption is one way to deliver to the city.
type ShippingOption struct {
	Fulfillment string `json:"fulfillment"`
	Code        string `json:"code"` // the service to send back as `service`
	Name        string `json:"name"`
	Fee         int64  `json:"fee"`
	ETADays     *int   `json:"eta_days"`
	Sample      bool   `json:"sample"` // an example fee of the test mode, labelled "contoh"
}

// PricedLine is a line as the server priced it.
type PricedLine struct {
	VariantID uuid.UUID `json:"variant_id"`
	Name      string    `json:"name"`
	Variant   string    `json:"variant"`
	Qty       int       `json:"qty"`
	UnitPrice int64     `json:"unit_price"`
	Amount    int64     `json:"amount"`
}

// Quote is the answer: lines, goods total (tax and rounding as the business set), shipping options and the chosen one.
type Quote struct {
	Lines       []PricedLine     `json:"lines"`
	Subtotal    int64            `json:"subtotal"`
	Tax         int64            `json:"tax"`
	Rounding    int64            `json:"rounding"`
	GoodsTotal  int64            `json:"goods_total"`
	WeightG     int              `json:"weight_g"`
	Options     []ShippingOption `json:"options"`
	ShippingFee int64            `json:"shipping_fee"`
	Total       int64            `json:"total"`
}

// Buyer is the personal data a buyer gives. It is kept minimal and never leaves the admin.
type Buyer struct {
	Recipient string
	Phone     string
	Address   string
	City      string
}

// NewOrder is what a buyer submits. ID and Token are made by the buyer's browser (UUIDv7 and 22 base64url
// characters): sending the same pair twice (a double tap, a retry) is one order.
type NewOrder struct {
	ID        uuid.UUID
	Token     string
	Quote     QuoteInput
	PayMethod string
	Buyer     Buyer
	Note      string
}

// Payment is the QRIS side of an order as the buyer's page shows it.
type Payment struct {
	Method    string     `json:"method"`
	Status    string     `json:"status"`
	QRPayload string     `json:"qr_payload"` // empty once paid or not QRIS
	ExpiresAt *time.Time `json:"expires_at"`
	Simulator bool       `json:"simulator"` // the page may offer "simulasi bayar" (mock provider)
	// TransferInfo is the owner's text for a manual transfer.
	TransferInfo string `json:"transfer_info"`
}

// Step is one entry of the timeline a buyer sees. No actor and no internal note.
type Step struct {
	Status string    `json:"status"`
	At     time.Time `json:"at"`
}

// Tracking is an order as its buyer sees it. No address, no phone, no name.
type Tracking struct {
	ID          uuid.UUID    `json:"id"`
	Code        string       `json:"code"`
	Status      string       `json:"status"`
	Fulfillment string       `json:"fulfillment"`
	Lines       []PricedLine `json:"lines"`
	GoodsTotal  int64        `json:"goods_total"`
	ShippingFee int64        `json:"shipping_fee"`
	Total       int64        `json:"total"`
	Payment     Payment      `json:"payment"`
	CourierName string       `json:"courier_name"`
	Service     string       `json:"service"`
	TrackingNo  string       `json:"tracking_no"`
	ShipStatus  string       `json:"ship_status"`
	Steps       []Step       `json:"steps"`
	CreatedAt   time.Time    `json:"created_at"`
	ShopName    string       `json:"shop_name"`
}

// Public is the buyer side of the module. A slug or token that is unknown, or a module that is off, is
// ErrShopNotFound or ErrOrderNotFound: nothing about any business leaks.
type Public interface {
	Shop(ctx context.Context, slug string) (Shop, error)
	Links(ctx context.Context, slug string) (LinkPage, error)
	ClickLink(ctx context.Context, slug string, id uuid.UUID) error
	Quote(ctx context.Context, slug string, in QuoteInput) (Quote, error)
	Place(ctx context.Context, slug string, in NewOrder) (Tracking, error)
	Track(ctx context.Context, token string) (Tracking, error)
	// SimulatePay is the mock provider's "bayar" button (dev and staging); not found when off.
	SimulatePay(ctx context.Context, token string) (Tracking, error)
	// Photo opens the thumbnail of a listed product of the shop; ErrNotFound without a photo or when it is not listed.
	Photo(ctx context.Context, slug string, productID uuid.UUID) (PhotoContent, error)
}

// PhotoContent is a product photo to stream; the caller closes Body.
type PhotoContent struct {
	Body        io.ReadCloser
	ContentType string
	Size        int64
}

// ---- admin side ----

// Settings of the shop (storefront_settings). Zero values of an unset shop are the defaults.
type Settings struct {
	Configured   bool      `json:"configured"`
	Slug         string    `json:"slug"`
	OutletID     uuid.UUID `json:"outlet_id"`
	Enabled      bool      `json:"enabled"`
	Accepting    bool      `json:"accepting"`
	StoreName    string    `json:"store_name"`
	Tagline      string    `json:"tagline"`
	Description  string    `json:"description"`
	OpensText    string    `json:"opens_text"`
	PayQRIS      bool      `json:"pay_qris"`
	PayTransfer  bool      `json:"pay_transfer"`
	PayCOD       bool      `json:"pay_cod"`
	TransferInfo string    `json:"transfer_info"`
	ShipPickup   bool      `json:"ship_pickup"`
	ShipCourier  bool      `json:"ship_courier"`
	ShipOwn      bool      `json:"ship_own"`
	OriginCity   string    `json:"origin_city"`
	LinkTitle    string    `json:"link_title"`
	LinkBio      string    `json:"link_bio"`
	// Latitude and Longitude are the map point of the shop, both or neither (docs/specs/modules/sales-storefront.md, G2).
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

// Overview is the admin landing: settings, what the providers can do and counts.
type Overview struct {
	Settings       Settings       `json:"settings"`
	QRISAvailable  bool           `json:"qris_available"`  // a payment provider is on and a QRIS method is enabled
	CourierMode    string         `json:"courier_mode"`    // "mock" or "none"
	Counts         map[string]int `json:"counts"`          // orders per status
	Listed         int            `json:"listed"`          // products on the catalog
	ShopURLPath    string         `json:"shop_url_path"`   // "/toko/<slug>", empty until set up
	LinkURLPath    string         `json:"link_url_path"`   // "/toko/<slug>/tautan"
	RetentionNotes string         `json:"retention_notes"` // shown beside the buyers' data
}

// CatalogProduct is a product with whether it is on the online catalog.
type CatalogProduct struct {
	ProductID   uuid.UUID  `json:"product_id"`
	Name        string     `json:"name"`
	CategoryID  *uuid.UUID `json:"category_id"`
	Listed      bool       `json:"listed"`
	Description string     `json:"description"`
	WeightG     int        `json:"weight_g"`
	Price       int64      `json:"price"`
}

// CatalogPatch lists or unlists one product.
type CatalogPatch struct {
	Listed      bool
	Description string
	WeightG     int
	Sort        int
}

// Rate is a row of the owner's own courier table.
type Rate struct {
	ID      uuid.UUID `json:"id"`
	City    string    `json:"city"`
	Fee     int64     `json:"fee"`
	ETADays *int      `json:"eta_days"`
}

// OrderRow is a line of the order list.
type OrderRow struct {
	ID            uuid.UUID `json:"id"`
	Code          string    `json:"code"`
	Status        string    `json:"status"`
	Fulfillment   string    `json:"fulfillment"`
	PayMethod     string    `json:"pay_method"`
	PaymentStatus string    `json:"payment_status"`
	GoodsTotal    int64     `json:"goods_total"`
	ShippingFee   int64     `json:"shipping_fee"`
	Total         int64     `json:"total"`
	Recipient     string    `json:"recipient"`
	Lines         int       `json:"lines"`
	BillLinked    bool      `json:"bill_linked"`
	CreatedAt     time.Time `json:"created_at"`
	StatusAt      time.Time `json:"status_at"`
}

// Event is one entry of the history of an order (admin).
type Event struct {
	Kind       string    `json:"kind"`
	FromStatus string    `json:"from_status"`
	ToStatus   string    `json:"to_status"`
	Note       string    `json:"note"`
	At         time.Time `json:"at"`
}

// ShipmentInfo is the delivery of an order as the owner sees it.
type ShipmentInfo struct {
	Kind        string  `json:"kind"`
	CourierName string  `json:"courier_name"`
	Service     string  `json:"service"`
	Fee         int64   `json:"fee"`
	Sample      bool    `json:"sample"`
	WeightG     int     `json:"weight_g"`
	TrackingNo  string  `json:"tracking_no"`
	Status      string  `json:"status"`
	History     []Event `json:"history"`
}

// OrderDetail is the full order for the owner, with the buyer's data (until it is anonymized).
type OrderDetail struct {
	OrderRow
	Lines        []PricedLine  `json:"line_items"`
	Buyer        *BuyerView    `json:"buyer"`
	Note         string        `json:"note"`
	ProofNote    string        `json:"proof_note"`
	Shipment     *ShipmentInfo `json:"shipment"`
	History      []Event       `json:"history"`
	Actions      []string      `json:"actions"` // what the owner may do now
	CourierSim   bool          `json:"courier_simulator"`
	TransferInfo string        `json:"transfer_info"`
}

// BuyerView is the buyer's data for the owner.
type BuyerView struct {
	Recipient  string `json:"recipient"`
	Phone      string `json:"phone"`
	Address    string `json:"address"`
	City       string `json:"city"`
	Anonymized bool   `json:"anonymized"`
}

// OrderAction is a move the owner makes.
type OrderAction struct {
	Action     string
	Note       string
	TrackingNo string
}

// LinkRow is a link of the link page for the owner, with its click count.
type LinkRow struct {
	ID      uuid.UUID `json:"id"`
	Kind    string    `json:"kind"`
	Label   string    `json:"label"`
	URL     string    `json:"url"`
	Enabled bool      `json:"enabled"`
	Sort    int       `json:"sort"`
	Clicks  int64     `json:"clicks"`
}

// LinkInput creates or changes a link.
type LinkInput struct {
	Kind    string
	Label   string
	URL     string
	Enabled bool
	Sort    int
}

// SettingsInput replaces the settings (every field is sent).
type SettingsInput = Settings

// Admin is the owner side of the module. Every method needs the module on (ErrNotActive otherwise).
type Admin interface {
	Overview(ctx context.Context, businessID uuid.UUID) (Overview, error)
	PutSettings(ctx context.Context, businessID uuid.UUID, in Settings) (Settings, error)
	Products(ctx context.Context, businessID uuid.UUID) ([]CatalogProduct, error)
	SetProduct(ctx context.Context, businessID, productID uuid.UUID, in CatalogPatch) error
	Rates(ctx context.Context, businessID uuid.UUID) ([]Rate, error)
	AddRate(ctx context.Context, businessID uuid.UUID, city string, fee int64, eta *int) (Rate, error)
	UpdateRate(ctx context.Context, businessID, id uuid.UUID, city string, fee int64, eta *int) (Rate, error)
	ArchiveRate(ctx context.Context, businessID, id uuid.UUID) error
	Orders(ctx context.Context, businessID uuid.UUID, status, after string, limit int) ([]OrderRow, string, error)
	Order(ctx context.Context, businessID, id uuid.UUID) (OrderDetail, error)
	Act(ctx context.Context, businessID, membershipID, id uuid.UUID, a OrderAction) (OrderDetail, error)
	// SimulateCourier is the mock courier's "simulate" button: it signs a notification and feeds it through the
	// webhook path. status is picked_up, in_transit, delivered or failed.
	SimulateCourier(ctx context.Context, businessID, id uuid.UUID, status string) (OrderDetail, error)
	AdminLinks(ctx context.Context, businessID uuid.UUID) ([]LinkRow, error)
	AddLink(ctx context.Context, businessID uuid.UUID, in LinkInput) (LinkRow, error)
	UpdateLink(ctx context.Context, businessID, id uuid.UUID, in LinkInput) (LinkRow, error)
	ArchiveLink(ctx context.Context, businessID, id uuid.UUID) error
	// HandleWebhook verifies and applies one courier notification.
	HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error
}

// Service is both sides of the module, what the HTTP layer holds.
type Service interface {
	Public
	Admin
}
