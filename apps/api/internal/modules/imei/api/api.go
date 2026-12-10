// Package api is the public surface of the module retail.imei (PAR-20 "IMEI dan nomor seri"): what the HTTP layer and
// the sync wiring may call. Everything else of the module stays internal (module-system.md section 5).
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registries.
const Key = "retail.imei"

// MutationLines is the push type that names the serials of each serialized line of a sold order (offline-sync.md).
const MutationLines = "retail.imei.lines"

// Sync entities this module serves to devices.
const (
	// EntityVariant: one record per serialized variant; the id is the variant id.
	EntityVariant = "imei_variant"
	// EntityUnit: one record per sellable unit of the device's outlet; the id is the unit id.
	EntityUnit = "imei_unit"
)

// Kinds of a serialized variant.
const (
	KindIMEI   = "imei"
	KindSerial = "serial"
)

// Statuses of a unit.
const (
	StatusInStock  = "in_stock"
	StatusSold     = "sold"
	StatusReturned = "returned"
)

// Codes of a rejected retail.imei.lines (unprocessable): shown in the device's "Perlu ditinjau" list.
const (
	RejectInvalidPayload = "invalid_payload"
	RejectModuleInactive = "module_inactive"
	RejectUnknownOrder   = "unknown_order"
	RejectUnknownLine    = "unknown_line"
)

// Review codes of an applied retail.imei.lines. The sale is stored either way; the owner looks at it.
const (
	// ReviewUnavailable: a named serial is unknown, belongs to another variant, or was already sold (two tills sold the
	// same number offline, or one till sold what the server had already sold). The unit stays with the first sale.
	ReviewUnavailable = "imei_unavailable"
	// ReviewMissing: a serialized line carries no serials, or fewer serials than its quantity.
	ReviewMissing = "imei_missing"
	// ReviewExtra: a line named more serials than its quantity; the extra ones were not recorded or locked.
	ReviewExtra = "imei_extra"
)

// Reasons a serial is refused on receiving.
const (
	RejectDuplicate     = "duplicate"
	RejectInvalidFormat = "invalid_format"
	RejectBadCheckDigit = "bad_check_digit"
)

// Problems of the admin API (api-conventions.md section 3).
var (
	ErrNotActive         = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNotFound          = apperr.New(apperr.KindNotFound, "imei_not_found", "Barang, outlet, atau unit tidak ditemukan")
	ErrInvalid           = apperr.New(apperr.KindUnprocessable, "imei_invalid", "Isian nomor tidak valid")
	ErrHasStock          = apperr.New(apperr.KindConflict, "imei_has_stock", "Masih ada unit di stok")
	ErrKindLocked        = apperr.New(apperr.KindConflict, "imei_kind_locked", "Jenis nomor tidak bisa diganti")
	ErrInvalidTransition = apperr.New(apperr.KindConflict, "imei_invalid_transition", "Status unit tidak bisa diubah begitu")
	ErrImportFile        = apperr.New(apperr.KindUnprocessable, "imei_import_file", "Berkas impor tidak bisa dibaca")
	ErrImportTooMany     = apperr.New(apperr.KindUnprocessable, "imei_import_too_many_rows", "Terlalu banyak baris di berkas")
	ErrTransferOff       = apperr.New(apperr.KindConflict, "imei_transfer_unavailable", "Pemindahan antar outlet belum tersedia")
	// ErrTransferStockPending: the units moved but the core stock step was refused (e.g. not enough stock at the source).
	ErrTransferStockPending = apperr.New(apperr.KindConflict, "imei_transfer_stock_pending", "Unit sudah pindah, stok inti belum")
	ErrTransferDone         = apperr.New(apperr.KindConflict, "imei_transfer_done", "Pemindahan sudah selesai di stok inti")
)

// MaxImportRows is the most data rows of one import file; MaxTransferUnits the most units of one transfer.
const (
	MaxImportRows    = 2000
	MaxTransferUnits = 500
)

// Statuses of a row of an import report ("ok" is the only one that is taken).
const (
	ImportOK             = "ok"
	ImportUnknownVariant = "unknown_variant"
	ImportNotSerialized  = "not_serialized"
	ImportMissingSerial  = "missing_serial"
	ImportMissingVariant = "missing_variant"
)

// VariantSummary is a serialized variant with its unit counts.
type VariantSummary struct {
	VariantID   uuid.UUID
	ProductID   uuid.UUID
	ProductName string
	VariantName string
	SKU         string
	Kind        string
	InStock     int32
	Returned    int32
	Sold        int32
}

// Unit is one physical unit.
type Unit struct {
	ID          uuid.UUID
	VariantID   uuid.UUID
	ProductName string
	VariantName string
	Serial      string
	Status      string
	OutletID    uuid.UUID
	Reference   *string
	SoldOrderID *uuid.UUID
	SoldAt      *time.Time
	CreatedAt   time.Time
}

// Event is one row of the history of a unit.
type Event struct {
	ID          uuid.UUID
	Event       string
	FromOutlet  *uuid.UUID
	TransferID  *uuid.UUID
	OrderID     *uuid.UUID
	OrderLineID *uuid.UUID
	RefundID    *uuid.UUID
	OutletID    *uuid.UUID
	Note        *string
	CreatedAt   time.Time
}

// UnitHistory is a unit with its events, oldest first.
type UnitHistory struct {
	Unit   Unit
	Events []Event
}

// ListFilter narrows the unit list. Zero values mean "any".
type ListFilter struct {
	VariantID uuid.UUID
	Status    string
	Query     string
	Before    uuid.UUID
	Limit     int
}

// ReceiveItem is one number to receive; ID is made by the caller (UUIDv7).
type ReceiveItem struct {
	ID     uuid.UUID
	Serial string
}

// Receive is a batch of numbers of one variant arriving at one outlet.
type Receive struct {
	VariantID uuid.UUID
	OutletID  uuid.UUID
	Reference string
	Items     []ReceiveItem
}

// Rejected is one number of a Receive that was not taken.
type Rejected struct {
	Serial string
	Code   string
}

// ReceiveResult says how many numbers were taken and which were not.
type ReceiveResult struct {
	Created  int
	Rejected []Rejected
}

// GapRow is the core stock and the serialized units of one variant in one outlet. CoreQty and Gap are decimal text;
// Gap = CoreQty - InStock.
type GapRow struct {
	VariantID   uuid.UUID
	ProductName string
	VariantName string
	SKU         string
	OutletID    uuid.UUID
	OutletName  string
	TrackStock  bool
	CoreQty     string
	InStock     int32
	Returned    int32
	Gap         string
}

// ImportRequest is an uploaded .xlsx or .csv of numbers to receive at one outlet. VariantID is the variant of rows
// without a sku (may be Nil when every row has one). DryRun reports without writing.
type ImportRequest struct {
	Data      []byte
	OutletID  uuid.UUID
	VariantID uuid.UUID
	Reference string
	DryRun    bool
}

// ImportRow is one row of the report. Status is ImportOK, ImportUnknownVariant, ... or one of the Reject* codes.
type ImportRow struct {
	Row     int
	Serial  string
	SKU     string
	Status  string
	Message string
}

// ImportResult says what the file holds (DryRun) or what was taken. Created is 0 on a dry run.
type ImportResult struct {
	DryRun    bool
	Committed bool
	TotalRows int
	ValidRows int
	Created   int
	Rows      []ImportRow
}

// TransferInput moves the given units between outlets. ID is the client's (UUIDv7) and is the id of the core stock
// transfer too.
type TransferInput struct {
	ID           uuid.UUID
	FromOutletID uuid.UUID
	ToOutletID   uuid.UUID
	Note         string
	UnitIDs      []uuid.UUID
}

// TransferResult says how many units moved now and how many an earlier request with the same id had moved.
type TransferResult struct {
	ID                  uuid.UUID
	Moved               int
	AlreadyMoved        int
	StockTransferNumber *string
}

// Actor is who changes something in the admin.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Service is the admin side of the module. Every method answers ErrNotActive when the module is off.
type Service interface {
	Variants(ctx context.Context, businessID uuid.UUID) ([]VariantSummary, error)
	SetVariant(ctx context.Context, businessID, variantID uuid.UUID, kind string, by Actor) (VariantSummary, error)
	RemoveVariant(ctx context.Context, businessID, variantID uuid.UUID, by Actor) error
	Units(ctx context.Context, businessID uuid.UUID, f ListFilter) ([]Unit, error)
	Receive(ctx context.Context, businessID uuid.UUID, in Receive, by Actor) (ReceiveResult, error)
	History(ctx context.Context, businessID, unitID uuid.UUID) (UnitHistory, error)
	Act(ctx context.Context, businessID, unitID uuid.UUID, action, note string, by Actor) (UnitHistory, error)
	// Gap compares core stock with the serialized units per variant and outlet (onlyGap: rows with a difference).
	// outlets is the caller's scope (nil: all); rows of other outlets are left out.
	Gap(ctx context.Context, businessID uuid.UUID, onlyGap bool, outlets []uuid.UUID) ([]GapRow, error)
	// Import reads a file of numbers for one outlet: a preview when DryRun, else the good rows are received.
	Import(ctx context.Context, businessID uuid.UUID, in ImportRequest, by Actor) (ImportResult, error)
	// ImportTemplate returns the empty template: format "xlsx" or "csv".
	ImportTemplate(format string) (data []byte, contentType, fileName string, err error)
	// Transfer moves units to another outlet together with the core stock of their variants.
	// outlets is the caller's scope (nil: all); it goes to the core stock transfer, which needs both outlets in it.
	Transfer(ctx context.Context, businessID uuid.UUID, in TransferInput, outlets []uuid.UUID, by Actor) (TransferResult, error)
	// CancelTransfer reverses a transfer whose core stock step cannot finish: the units that are still at the
	// destination go back to the source (an append-only "transferred" event each) and a draft core transfer is
	// cancelled. Refused (409 imei_transfer_done) once the core stock moved. Idempotent.
	CancelTransfer(ctx context.Context, businessID, transferID uuid.UUID, outlets []uuid.UUID, by Actor) (CancelTransferResult, error)
}

// CancelTransferResult says how many units went back and how many were left (sold or moved on since).
type CancelTransferResult struct {
	ID       uuid.UUID
	Returned int
	Left     int
}
