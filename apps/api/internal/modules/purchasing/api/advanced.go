package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// PAR-13: returns to a supplier, credit notes, the cost method, supplier import and export, and the purchasing
// report (docs/specs/modules/inventory-purchasing.md). Money is whole rupiah (int64), quantities decimal text.

// EventReturnSent is announced when a return leaves for the supplier (docs/architecture/events.md section 6).
const EventReturnSent = "purchase_return.sent"

// MethodCredit is the payment method of a credit note spent on a bill. It is not cash.
const MethodCredit = "credit"

// Cost methods (decision Q19: FIFO and LIFO are not built).
const (
	CostLast    = "last"
	CostAverage = "average"
)

// Statuses of a return to a supplier.
const (
	ReturnDraft     = "draft"
	ReturnSent      = "sent"
	ReturnCancelled = "cancelled"
)

// How a sent return is settled.
const (
	SettleBill   = "bill"   // taken off the open bills of the supplier; what is left becomes a credit note
	SettleCredit = "credit" // kept whole as a credit note
)

// Import limits and options of the supplier file.
const (
	MaxImportRows          = 2000
	MaxImportFileNameLen   = 200
	ImportModeAllOrNothing = "all_or_nothing"
	ImportModeValidOnly    = "valid_only"
	ImportExistingSkip     = "skip"
	ImportExistingUpdate   = "update"
	ImportCreate           = "create"
	ImportUpdate           = "update"
	ImportSkip             = "skip"
	ImportError            = "error"
)

// Report groupings.
const (
	GroupSupplier = "supplier"
	GroupDay      = "day"
	GroupMonth    = "month"
	MaxReportDays = 366
)

var (
	ErrReturnIDTaken   = apperr.New(apperr.KindConflict, "return_id_taken", "ID retur sudah dipakai")
	ErrInvalidReturn   = apperr.New(apperr.KindUnprocessable, "invalid_return", "Data retur tidak valid")
	ErrReturnNotDraft  = apperr.New(apperr.KindConflict, "return_not_draft", "Retur sudah dikirim atau dibatalkan")
	ErrReturnEmpty     = apperr.New(apperr.KindUnprocessable, "return_empty", "Retur belum punya barang")
	ErrCreditNotFound  = apperr.New(apperr.KindNotFound, "credit_not_found", "Nota kredit tidak ditemukan")
	ErrInvalidCredit   = apperr.New(apperr.KindUnprocessable, "invalid_credit_use", "Data pemakaian nota kredit tidak valid")
	ErrCreditExceeds   = apperr.New(apperr.KindUnprocessable, "credit_exceeds_balance", "Pemakaian melebihi sisa nota kredit")
	ErrCreditSupplier  = apperr.New(apperr.KindUnprocessable, "credit_supplier_mismatch", "Nota kredit dan tagihan beda supplier")
	ErrInvalidSettings = apperr.New(apperr.KindUnprocessable, "invalid_settings", "Pengaturan pembelian tidak valid")
	ErrInvalidReport   = apperr.New(apperr.KindUnprocessable, "invalid_report", "Filter laporan tidak valid")
	ErrImportFile      = apperr.New(apperr.KindUnprocessable, "import_file_invalid", "Berkas impor tidak bisa dibaca")
	ErrImportTooMany   = apperr.New(apperr.KindUnprocessable, "import_too_many_rows", "Berkas melebihi 2.000 baris").
				WithDetail("Pisahkan berkas menjadi beberapa bagian, paling banyak %d baris tiap berkas.", MaxImportRows)
	ErrInvalidFormat = apperr.New(apperr.KindUnprocessable, "invalid_format", "Format berkas harus xlsx atau csv")
)

// Settings of the module. CostMethod is CostLast (the default) or CostAverage.
type Settings struct {
	CostMethod string
}

// ReturnLine is one item sent back. Qty is decimal text.
type ReturnLine struct {
	ID        uuid.UUID
	VariantID uuid.UUID
	Name      string
	Qty       string
	UnitCost  int64
	LineTotal int64
}

// Return is a return to a supplier. Lines are filled by Return and every write, empty in lists. Credit fields are
// set once a sent return was worth money.
type Return struct {
	ID           uuid.UUID
	Number       string
	Status       string
	Settlement   string
	SupplierID   uuid.UUID
	SupplierName string
	OutletID     uuid.UUID
	OutletName   string
	Note         string
	Total        int64
	LineCount    int
	CreatedAt    time.Time
	SentAt       *time.Time
	CancelledAt  *time.Time
	CreditID     uuid.NullUUID
	CreditAmount int64
	CreditUsed   int64
	Lines        []ReturnLine
}

// ReturnLineInput is one item to send back. UnitCost nil takes the cost of the latest receipt of the item from
// this supplier (0 when there was none).
type ReturnLineInput struct {
	ID        uuid.UUID
	VariantID uuid.UUID
	Qty       string
	UnitCost  *int64
}

// ReturnInput creates or replaces a draft. The id is the client's (UUIDv7); creating the same id again returns the
// stored return.
type ReturnInput struct {
	ID         uuid.UUID
	SupplierID uuid.UUID
	OutletID   uuid.UUID
	Note       string
	Lines      []ReturnLineInput
}

// ReturnFilter selects returns. Status and SupplierID are optional. Outlets nil means every outlet.
type ReturnFilter struct {
	Outlets    []uuid.UUID
	Status     string
	SupplierID *uuid.UUID
	Limit      int
	Offset     int
}

// Credit is a credit note from a supplier: Amount, how much was Used on bills, Balance = Amount - Used.
type Credit struct {
	ID           uuid.UUID
	Number       string
	SupplierID   uuid.UUID
	SupplierName string
	ReturnID     uuid.UUID
	OutletID     uuid.UUID
	Amount       int64
	Used         int64
	Balance      int64
	CreatedAt    time.Time
}

// CreditFilter selects credit notes. OnlyOpen leaves out the ones that are used up.
type CreditFilter struct {
	Outlets    []uuid.UUID
	SupplierID *uuid.UUID
	OnlyOpen   bool
	Limit      int
	Offset     int
}

// CreditUseInput spends a credit note on a bill. ID is the client's (UUIDv7); the same id again returns the bill.
type CreditUseInput struct {
	ID       uuid.UUID
	CreditID uuid.UUID
	Amount   int64
}

// File is a generated download.
type File struct {
	Data        []byte
	ContentType string
	FileName    string
}

// ImportRequest is one uploaded supplier file.
type ImportRequest struct {
	FileName   string
	Data       []byte
	DryRun     bool
	Mode       string // ImportModeAllOrNothing (default) or ImportModeValidOnly
	OnExisting string // ImportExistingSkip (default) or ImportExistingUpdate: rows whose name exists
}

// ImportRowError is one problem: spreadsheet row (the header is row 1), column name, a stable code, a message.
type ImportRowError struct {
	Row     int
	Column  string
	Code    string
	Message string
}

// ImportRow is what happened (or would happen, in a dry run) to one data row.
type ImportRow struct {
	Row        int
	Action     string
	Name       string
	SupplierID *uuid.UUID
}

// ImportResult is the report of an import.
type ImportResult struct {
	DryRun    bool
	Committed bool
	Mode      string
	TotalRows int
	ValidRows int
	Created   int
	Updated   int
	Skipped   int
	Errors    []ImportRowError
	Rows      []ImportRow
}

// ReportQuery asks for the purchasing report. From and To are days of the business time zone (the zero time means
// the first of this month, and today). GroupBy is one of Group*, empty means GroupSupplier.
type ReportQuery struct {
	Outlets    []uuid.UUID
	From       time.Time
	To         time.Time
	SupplierID *uuid.UUID
	GroupBy    string
}

// ReportRow is one group of the report. Owed is only set when grouped by supplier (what is still owed to it now).
type ReportRow struct {
	Key        string
	Label      string
	SupplierID *uuid.UUID
	Receipts   int64
	Purchased  int64
	Returns    int64
	Returned   int64
	Net        int64
	Owed       *int64
}

// Report is purchases received minus returns sent, per group, with totals. Owed is what is owed to the suppliers in
// the rows now (hutang has no period).
type Report struct {
	From      time.Time
	To        time.Time
	GroupBy   string
	Rows      []ReportRow
	Receipts  int64
	Purchased int64
	Returns   int64
	Returned  int64
	Net       int64
	Owed      int64
}

// Advanced is the PAR-13 part of Service. Every method answers ErrNotActive when the module is off.
type Advanced interface {
	Settings(ctx context.Context, businessID uuid.UUID) (Settings, error)
	SetSettings(ctx context.Context, businessID uuid.UUID, in Settings, by Actor) (Settings, error)

	CreateReturn(ctx context.Context, businessID uuid.UUID, in ReturnInput, outlets []uuid.UUID, by Actor) (Return, error)
	Returns(ctx context.Context, businessID uuid.UUID, f ReturnFilter) ([]Return, error)
	Return(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID) (Return, error)
	SetReturn(ctx context.Context, businessID, id uuid.UUID, in ReturnInput, outlets []uuid.UUID) (Return, error)
	// SendReturn takes the goods off the stock of the outlet and settles the return (SettleBill or SettleCredit).
	// A return that is sent already answers as it is.
	SendReturn(ctx context.Context, businessID, id uuid.UUID, settlement string, outlets []uuid.UUID, by Actor) (Return, error)
	CancelReturn(ctx context.Context, businessID, id uuid.UUID, outlets []uuid.UUID, by Actor) (Return, error)

	Credits(ctx context.Context, businessID uuid.UUID, f CreditFilter) ([]Credit, error)
	ApplyCredit(ctx context.Context, businessID, billID uuid.UUID, in CreditUseInput, outlets []uuid.UUID, by Actor) (Bill, error)

	ImportSuppliers(ctx context.Context, businessID uuid.UUID, in ImportRequest, by Actor) (ImportResult, error)
	ImportTemplate(format string) (File, error)
	ExportSuppliers(ctx context.Context, businessID uuid.UUID, format string, includeArchived bool, by Actor) (File, error)

	Report(ctx context.Context, businessID uuid.UUID, q ReportQuery) (Report, error)
	ExportReport(ctx context.Context, businessID uuid.UUID, q ReportQuery, format string) (File, error)
}
