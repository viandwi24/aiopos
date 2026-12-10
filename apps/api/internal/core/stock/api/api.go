// Package api is the public surface of the stock domain (docs/specs/stock.md, CORE-28 and
// CORE-29): the admin service, the stock.adjust mutation and the codes the server answers with.
// HTTP handlers and other domains see only this package.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/apperr"
)

// MutationStockAdjust is the mutation a device pushes for a manual adjustment (offline-sync.md).
const MutationStockAdjust = "stock.adjust"

// Reasons of a movement in the ledger (stock_movements.reason).
const (
	ReasonSale          = "sale"
	ReasonVoid          = "void"
	ReasonRefund        = "refund"
	ReasonAdjustmentIn  = "adjustment_in"
	ReasonAdjustmentOut = "adjustment_out"
	ReasonOpname        = "opname"
	ReasonInitial       = "initial"
	// ReasonPurchase is stock received from a supplier (module inventory.purchasing, MOD-07).
	ReasonPurchase = "purchase"
	// ReasonTransferOut leaves the source outlet when a transfer is sent; ReasonTransferIn enters the
	// destination outlet when it is received (PKG-01). ref_type "transfer", ref_id the transfer.
	ReasonTransferOut = "transfer_out"
	ReasonTransferIn  = "transfer_in"
	// ReasonOpnameLateSync cancels a sale, void or refund movement that happened before a stock count
	// started but reached the server after that count was finished: the count already saw it on the
	// shelf (docs/specs/stock.md, CORE-29 rule 3). ref_type stock_count, ref_id the count,
	// ref_line_id the late movement.
	ReasonOpnameLateSync = "opname_late_sync"
)

// Reasons of a manual adjustment (CORE-29 rule 1). received only adds, damaged and lost only take
// away, correction goes either way.
const (
	AdjustReceived   = "received"   // barang masuk
	AdjustDamaged    = "damaged"    // rusak
	AdjustLost       = "lost"       // hilang
	AdjustCorrection = "correction" // koreksi
)

// AdjustReasons lists the reasons of a manual adjustment.
var AdjustReasons = []string{AdjustReceived, AdjustDamaged, AdjustLost, AdjustCorrection}

// Events the stock domain announces (docs/architecture/events.md).
const (
	EventMovementRecorded = "stock.movement_recorded"
	EventLow              = "stock.low"
)

// Count statuses (stock_counts.status).
const (
	CountDraft     = "draft"
	CountCompleted = "completed"
	CountCancelled = "cancelled"
)

// Codes of a rejected stock.adjust (unprocessable): nothing was written.
const (
	RejectInvalidPayload  = "invalid_payload"
	RejectUnknownActor    = "unknown_actor"
	RejectUnknownVariant  = "unknown_variant"
	RejectNotTracked      = "variant_not_tracked"
	RejectMovementIDTaken = "movement_id_taken"
)

// Codes of needs_review: the adjustment is applied and an admin looks at it.
const (
	ReviewActorDisabled   = "actor_disabled"
	ReviewActorOutlet     = "actor_outlet"
	ReviewApproverChanged = "approver_changed"
)

// Errors of the admin API. Codes are a contract: never rename.
var (
	ErrNotFound        = apperr.New(apperr.KindNotFound, "not_found", "Tidak ditemukan")
	ErrNotTracked      = apperr.New(apperr.KindUnprocessable, RejectNotTracked, "Stok produk ini tidak dilacak")
	ErrMovementIDTaken = apperr.New(apperr.KindConflict, RejectMovementIDTaken, "ID gerakan stok sudah dipakai")
	ErrCountInProgress = apperr.New(apperr.KindConflict, "count_in_progress", "Masih ada opname yang berjalan di outlet ini")
	ErrCountClosed     = apperr.New(apperr.KindConflict, "count_closed", "Opname sudah selesai atau dibatalkan")
	ErrCountEmpty      = apperr.New(apperr.KindUnprocessable, "count_empty", "Opname belum punya hitungan")
	ErrCountIDTaken    = apperr.New(apperr.KindConflict, "count_id_taken", "ID opname sudah dipakai")
)

// Stock import from a spreadsheet (PAR-05).
const (
	// MaxImportRows is the most data rows of one stock import file.
	MaxImportRows = 5000
	// RefStockImport is the ref_type of the movements an import writes; ref_id is the import.
	RefStockImport     = "stock_import"
	ImportAllOrNothing = "all_or_nothing"
	ImportValidOnly    = "valid_only"
	// Row actions of an import.
	ImportAdjust = "adjust"
	ImportSkip   = "skip"
	ImportError  = "error"
)

// Errors of the stock import. Codes are a contract: never rename.
var (
	ErrImportFile        = apperr.New(apperr.KindUnprocessable, "import_file_invalid", "Berkas impor stok tidak bisa dibaca")
	ErrImportTooManyRows = apperr.New(apperr.KindUnprocessable, "import_too_many_rows", "Berkas melebihi 5.000 baris").
				WithDetail("Pecah berkas menjadi beberapa bagian, masing-masing paling banyak 5.000 baris.")
)

// ImportRequest is one uploaded stock file for one outlet. Each row names a variant by SKU or barcode
// and either the physical count (the movement is the difference from what the system holds) or the
// difference itself.
type ImportRequest struct {
	FileName string
	Data     []byte
	OutletID uuid.UUID
	Mode     string // ImportAllOrNothing (default) or ImportValidOnly
	DryRun   bool
}

// ImportRowError is one problem: spreadsheet row (the header is row 1), column, stable code, message.
type ImportRowError struct {
	Row     int
	Column  string
	Code    string
	Message string
}

// ImportRow is what happened (or would happen, in a dry run) to one data row. Quantities are decimal text.
type ImportRow struct {
	Row         int
	Action      string
	SKU         string
	ProductName string
	VariantName string
	Before      string
	Delta       string
	After       string
}

// ImportResult is the report of a stock import. ImportID is set when movements were written.
type ImportResult struct {
	ImportID  *uuid.UUID
	DryRun    bool
	Committed bool
	Mode      string
	TotalRows int
	ValidRows int
	Adjusted  int
	Skipped   int
	Errors    []ImportRowError
	Rows      []ImportRow
}

// Transfer statuses (stock_transfers.status).
const (
	TransferDraft     = "draft"
	TransferSent      = "sent"
	TransferReceived  = "received"
	TransferCancelled = "cancelled"
)

// Errors of stock transfers (PKG-01). Codes are a contract: never rename.
var (
	ErrTransferIDTaken     = apperr.New(apperr.KindConflict, "transfer_id_taken", "ID transfer sudah dipakai")
	ErrTransferSameOutlet  = apperr.New(apperr.KindUnprocessable, "transfer_same_outlet", "Outlet asal dan tujuan harus berbeda")
	ErrTransferNotDraft    = apperr.New(apperr.KindConflict, "transfer_not_draft", "Transfer sudah dikirim atau dibatalkan")
	ErrTransferNotSent     = apperr.New(apperr.KindConflict, "transfer_not_sent", "Transfer belum dikirim atau sudah selesai")
	ErrTransferEmpty       = apperr.New(apperr.KindUnprocessable, "transfer_empty", "Transfer belum punya barang")
	ErrTransferNotCancel   = apperr.New(apperr.KindConflict, "transfer_not_cancellable", "Transfer yang sudah dikirim tidak bisa dibatalkan")
	ErrReceiveExceeds      = apperr.New(apperr.KindUnprocessable, "receive_exceeds_sent", "Jumlah diterima melebihi yang dikirim")
	ErrTransferOutletInact = apperr.New(apperr.KindConflict, "outlet_archived", "Outlet sudah diarsipkan")
)

// MaxTransferLines is the most lines one transfer may hold.
const MaxTransferLines = 500

// Transfer is a stock transfer between two outlets of one business. Quantities are decimal text.
type Transfer struct {
	ID             uuid.UUID
	Number         string
	FromOutletID   uuid.UUID
	FromOutletName string
	ToOutletID     uuid.UUID
	ToOutletName   string
	Status         string
	Note           string
	CreatedBy      *uuid.UUID
	CreatedByName  string
	CreatedAt      time.Time
	SentAt         *time.Time
	ClosedAt       *time.Time
	LineCount      int
	Lines          []TransferLine    // filled by Transfer and every write; empty in lists
	Receipts       []TransferReceipt // idem
}

// TransferLine is one variant of a transfer. ShortQty is what was sent and never received, only
// once the transfer is received (closed): that part left the source and arrived nowhere.
type TransferLine struct {
	VariantID   uuid.UUID
	ProductName string
	VariantName string
	SKU         string
	Qty         string
	ReceivedQty string
	ShortQty    *string
}

// TransferReceipt is one receive request of a transfer.
type TransferReceipt struct {
	ID             uuid.UUID
	ReceivedAt     time.Time
	ReceivedByName string
	ClosedShort    bool
	Note           string
}

// TransferLineInput is one variant and the quantity to move (more than zero).
type TransferLineInput struct {
	VariantID uuid.UUID
	Qty       string
}

// TransferInput creates a draft transfer. The id is the client's (UUIDv7); creating the same id with the
// same content again returns the stored transfer.
type TransferInput struct {
	ID           uuid.UUID
	FromOutletID uuid.UUID
	ToOutletID   uuid.UUID
	Note         string
	Lines        []TransferLineInput
}

// ReceiveInput records what arrived. ReceiptID is the client's (UUIDv7): resending the request with
// the same id writes nothing twice. CloseShort closes the transfer even if some lines are short.
type ReceiveInput struct {
	ReceiptID  uuid.UUID
	Lines      []TransferLineInput // quantities received now, not totals
	CloseShort bool
	Note       string
}

// TransferService is the admin side of stock transfers (PKG-01). Outlets passed as a scope are the
// caller's (nil: all). A transfer is visible when either outlet is in scope; creating and sending
// need the source in scope, receiving the destination.
type TransferService interface {
	CreateTransfer(ctx context.Context, businessID uuid.UUID, in TransferInput, outlets []uuid.UUID, by Actor) (Transfer, error)
	Transfers(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, status, cursor string, limit int) ([]Transfer, string, error)
	Transfer(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (Transfer, error)
	SetTransferLines(ctx context.Context, businessID, id uuid.UUID, note *string, lines []TransferLineInput, outlets []uuid.UUID, by Actor) (Transfer, error)
	SendTransfer(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by Actor) (Transfer, error)
	ReceiveTransfer(ctx context.Context, businessID, id uuid.UUID, in ReceiveInput, outlets []uuid.UUID, by Actor) (Transfer, error)
	CancelTransfer(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by Actor) (Transfer, error)
	// SendReceiveTransfer sends a draft and receives it in full in one transaction (PAR-23). Both outlets
	// must be in scope.
	SendReceiveTransfer(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by Actor) (Transfer, error)
}

// MaxCountLines is the most lines one request may set, and the most a count may hold.
const MaxCountLines = 2000

// Actor is who acts in the admin.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Level is the stock of one variant in one outlet. Quantities are decimal text (up to three
// decimals), never floats.
type Level struct {
	VariantID   uuid.UUID
	ProductID   uuid.UUID
	CategoryID  *uuid.UUID // nil: the product has no category
	ProductName string
	VariantName string
	SKU         string
	OutletID    uuid.UUID
	OutletName  string
	OnHand      string
	MinStock    *string // nil: no warning level
	Low         bool    // at or below MinStock
	Negative    bool    // below zero (sold more than recorded)
	UpdatedAt   *time.Time
}

// LevelQuery filters the levels. Outlets nil means every outlet.
type LevelQuery struct {
	Outlets    []uuid.UUID
	VariantID  *uuid.UUID
	CategoryID *uuid.UUID // only products of this category
	Search     string
	AlertsOnly bool
	Cursor     string
	Limit      int
}

// Movement is one row of the ledger with what explains it (CORE-28 rule 5).
type Movement struct {
	ID           uuid.UUID
	OutletID     uuid.UUID
	OutletName   string
	VariantID    uuid.UUID
	ProductName  string
	VariantName  string
	SKU          string
	QtyDelta     string
	Reason       string
	AdjustReason string
	RefType      string
	RefID        *uuid.UUID
	RefLineID    *uuid.UUID
	RefNumber    string // the receipt number of the order or of the refunded order
	Note         string
	ActorID      *uuid.UUID
	ActorName    string
	DeviceID     *uuid.UUID
	DeviceName   string
	CreatedAt    time.Time
	RecordedAt   time.Time
}

// MovementQuery filters the history. Outlets nil means every outlet.
type MovementQuery struct {
	Outlets   []uuid.UUID
	VariantID *uuid.UUID
	Reason    string
	Search    string // part of the product or variant name or the SKU, any case
	Cursor    string
	Limit     int
}

// Adjustment is a manual adjustment from the admin (CORE-29 rule 1).
type Adjustment struct {
	ID        uuid.UUID
	OutletID  uuid.UUID
	VariantID uuid.UUID
	QtyDelta  string // signed decimal text, not zero
	Reason    string // one of AdjustReasons
	Note      string
}

// Count is a stock count (opname) with its lines.
type Count struct {
	ID            uuid.UUID
	OutletID      uuid.UUID
	OutletName    string
	Status        string
	StartedAt     time.Time
	ClosedAt      *time.Time
	Note          string
	CreatedBy     uuid.UUID
	CreatedByName string
	ClosedBy      *uuid.UUID
	ClosedByName  string
	LineCount     int
	Lines         []CountLine // filled by Count, SetCountLines, FinishCount; empty in lists
}

// CountLine is one counted variant. SystemQty is the ledger at the start of the count;
// Difference = CountedQty - SystemQty, the movement written when the count is finished.
type CountLine struct {
	VariantID     uuid.UUID
	ProductName   string
	VariantName   string
	SKU           string
	CountedQty    string
	SystemQty     string
	Difference    string
	CountedBy     *uuid.UUID
	CountedByName string
	UpdatedAt     time.Time
}

// CountLineInput sets (CountedQty) or removes (nil) the count of a variant in a draft.
type CountLineInput struct {
	VariantID  uuid.UUID
	CountedQty *string
}

// Service is the admin side of stock. Outlets passed as a scope are the caller's (nil: all); a
// count or variant outside them is answered like one that does not exist.
type Service interface {
	TransferService

	Levels(ctx context.Context, businessID uuid.UUID, q LevelQuery) ([]Level, string, error)
	Movements(ctx context.Context, businessID uuid.UUID, q MovementQuery) ([]Movement, string, error)
	Adjust(ctx context.Context, businessID uuid.UUID, in Adjustment, by Actor) (Movement, error)
	SetMinStock(ctx context.Context, businessID, variantID uuid.UUID, minStock *string, by Actor) (*string, error)
	// ImportAdjustments reads an .xlsx or .csv file and writes one adjustment movement per variant
	// that differs, all with ref_type stock_import (PAR-05). The outlet must be in the caller's scope
	// (the handler checks it).
	ImportAdjustments(ctx context.Context, businessID uuid.UUID, in ImportRequest, by Actor) (ImportResult, error)
	// ImportTemplate returns the empty template: format "xlsx" or "csv".
	ImportTemplate(format string) (data []byte, contentType, fileName string, err error)

	StartCount(ctx context.Context, businessID, id, outletID uuid.UUID, note string, by Actor) (Count, error)
	Counts(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, status, cursor string, limit int) ([]Count, string, error)
	Count(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (Count, error)
	SetCountLines(ctx context.Context, businessID, id uuid.UUID, lines []CountLineInput, outlets []uuid.UUID, by Actor) (Count, error)
	FinishCount(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by Actor) (Count, error)
	CancelCount(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by Actor) (Count, error)
}

// PurchaseLine is one variant of a goods receipt. Qty is decimal text (up to three decimals), more
// than zero. LineID is the id of the receipt line: the movement it writes is keyed by it, so
// receiving the same line twice writes one movement (idempotent).
type PurchaseLine struct {
	LineID    uuid.UUID
	VariantID uuid.UUID
	Qty       string
	UnitCost  int64 // whole rupiah per unit; only used with UpdateCost
}

// PurchaseReceipt is the stock side of a goods receipt of the module inventory.purchasing (MOD-07).
// UpdateCost sets the cost (HPP) of each variant with a unit cost above zero to that cost (the
// last purchase cost wins; docs/specs/modules/inventory-purchasing.md).
type PurchaseReceipt struct {
	ReceiptID  uuid.UUID
	Number     string
	OutletID   uuid.UUID
	Lines      []PurchaseLine
	UpdateCost bool
	CreatedBy  uuid.NullUUID
	At         time.Time
}

// PurchaseReceiver writes the stock IN movements ("purchase", append-only) of a goods receipt in the
// caller's transaction, so the receipt and the stock commit or fail together. A variant whose stock is
// not tracked is refused (ErrNotTracked); an unknown or archived one is ErrNotFound.
type PurchaseReceiver interface {
	ReceivePurchase(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in PurchaseReceipt) error
}
