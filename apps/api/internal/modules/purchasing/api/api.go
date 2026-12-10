// Package api is the public surface of the module inventory.purchasing (MOD-07,
// docs/specs/modules/inventory-purchasing.md): what the HTTP layer may call and the codes it answers
// with. Everything else of the module stays internal (module-system.md section 5).
//
// Money is whole rupiah (int64). Quantities are decimal text with up to three decimals, like core
// stock, and whole numbers for ingredients. Nothing here is a float.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "inventory.purchasing"

// RecipesKey is the module whose ingredients may be bought too (optional).
const RecipesKey = "fnb.recipes"

// Events the module announces (docs/architecture/events.md). The accounting module subscribes.
const (
	EventReceived       = "purchase.received"
	EventPaymentCreated = "supplier_payment.created"
)

// Kinds of an order line.
const (
	KindVariant    = "variant"
	KindIngredient = "ingredient"
)

// Statuses of a purchase order.
const (
	StatusDraft     = "draft"
	StatusOrdered   = "ordered"
	StatusPartial   = "partial"
	StatusReceived  = "received"
	StatusClosed    = "closed"
	StatusCancelled = "cancelled"
)

// Payment methods.
const (
	MethodCash     = "cash"
	MethodTransfer = "transfer"
)

// Bill filters.
const (
	BillsOpen    = "open"
	BillsOverdue = "overdue"
	BillsPaid    = "paid"
	BillsAll     = "all"
)

// Limits. With MaxUnitCost and MaxQtyMilli the line total (cost x qty / 1000) stays below 1e18, far
// under the bigint limit (9.2e18), and a purchase order of MaxLines lines stays below it too.
const (
	MaxLines          = 200
	MaxUnitCost int64 = 1_000_000_000 // rupiah per unit
	MaxQtyMilli int64 = 1_000_000_000 // one million units, in thousandths
)

// Errors. Codes are a contract: never rename.
var (
	ErrNotActive          = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNotFound           = apperr.New(apperr.KindNotFound, "not_found", "Tidak ditemukan")
	ErrSupplierIDTaken    = apperr.New(apperr.KindConflict, "supplier_id_taken", "ID supplier sudah dipakai")
	ErrSupplierNameTaken  = apperr.New(apperr.KindConflict, "supplier_name_taken", "Nama supplier sudah dipakai")
	ErrSupplierArchived   = apperr.New(apperr.KindUnprocessable, "supplier_archived", "Supplier sudah diarsipkan")
	ErrSupplierHasOpen    = apperr.New(apperr.KindConflict, "supplier_has_open_items", "Supplier masih punya pembelian berjalan atau hutang")
	ErrInvalidSupplier    = apperr.New(apperr.KindUnprocessable, "invalid_supplier", "Data supplier tidak valid")
	ErrOrderIDTaken       = apperr.New(apperr.KindConflict, "order_id_taken", "ID pembelian sudah dipakai")
	ErrInvalidOrder       = apperr.New(apperr.KindUnprocessable, "invalid_order", "Data pembelian tidak valid")
	ErrOrderNotDraft      = apperr.New(apperr.KindConflict, "order_not_draft", "Pembelian sudah dipesan, tidak bisa diubah")
	ErrOrderEmpty         = apperr.New(apperr.KindUnprocessable, "order_empty", "Pembelian belum punya barang")
	ErrOrderNotReceivable = apperr.New(apperr.KindConflict, "order_not_receivable", "Pembelian belum dipesan atau sudah selesai")
	ErrOrderNotCancel     = apperr.New(apperr.KindConflict, "order_not_cancellable", "Pembelian yang sudah menerima barang tidak bisa dibatalkan")
	ErrOrderNotClosable   = apperr.New(apperr.KindConflict, "order_not_closable", "Pembelian belum menerima barang atau sudah selesai")
	ErrInvalidReceipt     = apperr.New(apperr.KindUnprocessable, "invalid_receipt", "Data penerimaan tidak valid")
	ErrReceiptIDTaken     = apperr.New(apperr.KindConflict, "receipt_id_taken", "ID penerimaan sudah dipakai")
	ErrReceiveExceeds     = apperr.New(apperr.KindUnprocessable, "receive_exceeds_ordered", "Jumlah diterima melebihi yang dipesan")
	ErrItemUnknown        = apperr.New(apperr.KindUnprocessable, "item_unknown", "Barang tidak ditemukan atau sudah diarsipkan")
	ErrItemNotTracked     = apperr.New(apperr.KindUnprocessable, "variant_not_tracked", "Stok produk ini tidak dilacak")
	ErrIngredientsOff     = apperr.New(apperr.KindUnprocessable, "ingredients_not_available", "Bahan baku butuh modul Resep dan bahan baku yang aktif")
	ErrOutletInvalid      = apperr.New(apperr.KindUnprocessable, "outlet_invalid", "Outlet tidak ada atau sudah diarsipkan")
	ErrBillNotFound       = apperr.New(apperr.KindNotFound, "bill_not_found", "Tagihan supplier tidak ditemukan")
	ErrPaymentIDTaken     = apperr.New(apperr.KindConflict, "payment_id_taken", "ID pembayaran sudah dipakai")
	ErrInvalidPayment     = apperr.New(apperr.KindUnprocessable, "invalid_payment", "Data pembayaran tidak valid")
	ErrPaymentExceeds     = apperr.New(apperr.KindUnprocessable, "payment_exceeds_balance", "Pembayaran melebihi sisa hutang")
)

// Actor is who acts in the admin.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Supplier is a party goods are bought from. Outstanding and Overdue are what is still owed to it.
type Supplier struct {
	ID          uuid.UUID
	Name        string
	Contact     string
	Phone       string
	Address     string
	Note        string
	TermDays    int
	Archived    bool
	Outstanding int64
	Overdue     int64
	UpdatedAt   time.Time
}

// NewSupplier creates a supplier. ID is a client UUIDv7.
type NewSupplier struct {
	ID       uuid.UUID
	Name     string
	Contact  string
	Phone    string
	Address  string
	Note     string
	TermDays int
}

// SupplierPatch changes a supplier; nil leaves a field as it is, an empty text clears it.
type SupplierPatch struct {
	Name     *string
	Contact  *string
	Phone    *string
	Address  *string
	Note     *string
	TermDays *int
	Archived *bool
}

// OrderLine is one item of a purchase order. Qty and Received are decimal text. LineTotal is
// round(UnitCost x Qty) in rupiah.
type OrderLine struct {
	ID        uuid.UUID
	Kind      string
	ItemID    uuid.UUID
	Name      string
	Unit      string
	Qty       string
	Received  string
	UnitCost  int64
	LineTotal int64
}

// Order is a purchase order. Lines and Receipts are filled by Order and every write, empty in lists.
type Order struct {
	ID           uuid.UUID
	Number       string
	Status       string
	SupplierID   uuid.UUID
	SupplierName string
	OutletID     uuid.UUID
	OutletName   string
	ExpectedDate *time.Time
	Note         string
	Total        int64
	LineCount    int
	CreatedAt    time.Time
	OrderedAt    *time.Time
	ClosedAt     *time.Time
	CancelledAt  *time.Time
	Lines        []OrderLine
	Receipts     []Receipt
}

// LineInput is one item to order. ID is optional (UUIDv7 from the client; generated when empty).
type LineInput struct {
	ID       uuid.UUID
	Kind     string
	ItemID   uuid.UUID
	Qty      string
	UnitCost int64
}

// OrderInput creates or replaces a draft. The id is the client's (UUIDv7); creating the same id again
// returns the stored order.
type OrderInput struct {
	ID           uuid.UUID
	SupplierID   uuid.UUID
	OutletID     uuid.UUID
	ExpectedDate *time.Time
	Note         string
	Lines        []LineInput
}

// OrderFilter selects orders. Status and SupplierID are optional. Outlets nil means every outlet.
type OrderFilter struct {
	Outlets    []uuid.UUID
	Status     string
	SupplierID *uuid.UUID
	Limit      int
	Offset     int
}

// ReceiptLine is what arrived of one order line.
type ReceiptLine struct {
	ID          uuid.UUID
	OrderLineID uuid.UUID
	Kind        string
	ItemID      uuid.UUID
	Name        string
	Qty         string
	UnitCost    int64
	LineTotal   int64
}

// Receipt is one goods receipt of an order. BillID is empty when the receipt cost nothing.
type Receipt struct {
	ID          uuid.UUID
	Number      string
	OrderID     uuid.UUID
	Total       int64
	CostUpdated bool
	Note        string
	ReceivedAt  time.Time
	BillID      uuid.NullUUID
	DueDate     *time.Time
	Lines       []ReceiptLine
}

// ReceiveLine is the quantity that arrived now (not a total) of one order line. UnitCost nil keeps the
// price of the order line.
type ReceiveLine struct {
	OrderLineID uuid.UUID
	Qty         string
	UnitCost    *int64
}

// ReceiveInput records a goods receipt. ReceiptID is the client's (UUIDv7): sending it again writes
// nothing twice. DueDate nil means receipt day + the supplier's term. UpdateCost asks to set the cost
// (HPP) of the items to the unit cost of this receipt.
type ReceiveInput struct {
	ReceiptID  uuid.UUID
	Lines      []ReceiveLine
	DueDate    *time.Time
	UpdateCost bool
	Note       string
}

// Payment is money paid to a supplier against a bill. Append-only.
type Payment struct {
	ID        uuid.UUID
	BillID    uuid.UUID
	Amount    int64
	Method    string
	PaidAt    time.Time
	Note      string
	CreatedBy uuid.NullUUID
}

// Bill is hutang supplier: what a receipt cost, what was paid, and when it is due. Balance = Amount - Paid.
// DaysOverdue is days past DueDate in business time (0 when not yet due or when paid).
type Bill struct {
	ID           uuid.UUID
	Number       string
	SupplierID   uuid.UUID
	SupplierName string
	OrderID      uuid.UUID
	ReceiptID    uuid.UUID
	OutletID     uuid.UUID
	Amount       int64
	Paid         int64
	Balance      int64
	DueDate      time.Time
	DaysOverdue  int
	Status       string // open, overdue, paid
	CreatedAt    time.Time
	Payments     []Payment // filled by Bill and Pay, empty in lists
}

// BillFilter selects bills. Status is one of Bills*. Outlets nil means every outlet.
type BillFilter struct {
	Outlets    []uuid.UUID
	Status     string
	SupplierID *uuid.UUID
	Limit      int
	Offset     int
}

// PaymentInput pays (part of) a bill. ID is the client's (UUIDv7); the same id again returns the
// stored payment. PaidAt nil means now.
type PaymentInput struct {
	ID     uuid.UUID
	Amount int64
	Method string
	PaidAt *time.Time
	Note   string
}

// Aging is the open payables by days past the due date.
type Aging struct {
	Current    int64 // not yet due
	Days1To30  int64
	Days31To60 int64
	Days61To90 int64
	Over90     int64
}

// Summary is the payables overview, in business time. DueSoon is due within 7 days (today included).
type Summary struct {
	Outstanding  int64
	OpenCount    int64
	Overdue      int64
	OverdueCount int64
	DueSoon      int64
	DueSoonCount int64
	Aging        Aging
}

// Service is the admin side of the module. Outlets passed as a scope are the caller's (nil: all);
// an order or bill outside them is answered like one that does not exist. 409 module_not_active when
// the module is off.
type Service interface {
	Suppliers(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]Supplier, error)
	CreateSupplier(ctx context.Context, businessID uuid.UUID, in NewSupplier) (Supplier, error)
	UpdateSupplier(ctx context.Context, businessID, id uuid.UUID, p SupplierPatch) (Supplier, error)

	CreateOrder(ctx context.Context, businessID uuid.UUID, in OrderInput, outlets []uuid.UUID, by Actor) (Order, error)
	Orders(ctx context.Context, businessID uuid.UUID, f OrderFilter) ([]Order, error)
	Order(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (Order, error)
	SetOrder(ctx context.Context, businessID, id uuid.UUID, in OrderInput, outlets []uuid.UUID) (Order, error)
	PlaceOrder(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (Order, error)
	Receive(ctx context.Context, businessID, id uuid.UUID, in ReceiveInput, outlets []uuid.UUID, by Actor) (Order, error)
	CancelOrder(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (Order, error)
	CloseOrder(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (Order, error)

	Bills(ctx context.Context, businessID uuid.UUID, f BillFilter) ([]Bill, error)
	Bill(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (Bill, error)
	Pay(ctx context.Context, businessID, billID uuid.UUID, in PaymentInput, outlets []uuid.UUID, by Actor) (Bill, error)
	Summary(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID) (Summary, error)

	Advanced
	InvoiceScans
}

// IngredientInfo is what an order needs to know about an ingredient of the module fnb.recipes.
type IngredientInfo struct {
	ID       uuid.UUID
	Name     string
	Unit     string
	Archived bool
}

// IngredientReceive is one ingredient line of a goods receipt. LineID is the receipt line id.
type IngredientReceive struct {
	LineID       uuid.UUID
	ReceiptID    uuid.UUID
	Number       string
	IngredientID uuid.UUID
	Qty          int64 // whole units
	UnitCost     int64
	UpdateCost   bool
	CreatedBy    uuid.NullUUID
	At           time.Time
}

// Ingredients is the optional port to the module fnb.recipes. cmd/api wires it (modules never import
// each other); nil means ingredients cannot be bought. Both calls run in the caller's transaction.
type Ingredients interface {
	Info(ctx context.Context, tx pgx.Tx, businessID, id uuid.UUID) (IngredientInfo, error)
	Receive(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in IngredientReceive) error
}
