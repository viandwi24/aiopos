package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/platform/apperr"
)

// PAR-22: an invoice from a photo or PDF (docs/specs/modules/inventory-purchasing.md "Faktur dari foto"). A reader
// behind INVOICE_AI_PROVIDER (only a mock is built) turns the upload into a draft; the owner reviews and maps it,
// and only then is a draft purchase order made. Nothing here writes stock.

// Statuses of an invoice scan.
const (
	InvoiceReady     = "ready"
	InvoiceFailed    = "failed"
	InvoiceConverted = "converted"
	InvoiceDiscarded = "discarded"
)

// Limits of an invoice upload. An image also obeys the pixel limit and the size limit of the product photos
// (STORAGE_MAX_BYTES, internal/platform/storage); a PDF has its own size limit and is never decoded, rendered or
// converted on the server.
const (
	MaxInvoicePDFBytes int64 = 5 << 20
	MaxInvoiceNameLen        = 200
)

// Errors of invoice scans. Codes are a contract: never rename.
var (
	ErrInvoiceOff      = apperr.New(apperr.KindUnavailable, "invoice_ai_disabled", "Pembaca faktur belum diaktifkan di server ini")
	ErrInvoiceIDTaken  = apperr.New(apperr.KindConflict, "invoice_id_taken", "ID faktur sudah dipakai")
	ErrInvoiceNotReady = apperr.New(apperr.KindConflict, "invoice_not_ready", "Faktur ini sudah dibuat pembelian, dibuang, atau gagal dibaca")
	ErrInvoiceUnmapped = apperr.New(apperr.KindUnprocessable, "invoice_unmapped", "Ada baris faktur yang belum dipetakan ke barang")
	ErrInvoiceInvalid  = apperr.New(apperr.KindUnprocessable, "invalid_invoice", "Data faktur tidak valid")
	ErrInvoiceReader   = apperr.New(apperr.KindUnavailable, "invoice_reader_failed", "Pembaca faktur gagal membaca berkas. Coba lagi nanti")
)

// InvoiceConfig is what the admin needs before it shows the upload: which reader is set, and the limits.
type InvoiceConfig struct {
	Provider      string
	Enabled       bool
	Mock          bool // true: results are samples, labelled "Mode uji (tiruan)"
	MaxImageBytes int64
	MaxPDFBytes   int64
}

// InvoiceLine is one line of the invoice: what the reader said (Name, Qty, Unit, UnitCost) and what the owner mapped
// it to. Qty is decimal text with up to three decimals, UnitCost whole rupiah, LineTotal = round(UnitCost x Qty).
// ItemID empty and Skip false means the line is not mapped yet. Suggested is true while ItemID is the server's
// guess, not yet confirmed by the owner.
type InvoiceLine struct {
	ID        uuid.UUID
	Name      string
	Qty       string
	Unit      string
	UnitCost  int64
	Kind      string
	ItemID    uuid.NullUUID
	ItemName  string
	Suggested bool
	Skip      bool
	LineTotal int64
}

// InvoiceScan is one uploaded invoice. DuplicateOf names an earlier scan of the very same file.
type InvoiceScan struct {
	ID           uuid.UUID
	Status       string
	Provider     string
	Mock         bool
	FileName     string
	ContentType  string
	Bytes        int64
	Width        int
	Height       int
	HasThumb     bool
	SupplierText string
	SupplierID   uuid.NullUUID
	InvoiceNo    string
	InvoiceDate  *time.Time
	Lines        []InvoiceLine
	Total        int64
	OrderID      uuid.NullUUID
	Error        string
	DuplicateOf  uuid.NullUUID
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ConvertedAt  *time.Time
}

// InvoiceUpload is one upload. ID is the client's UUIDv7 (the same id again returns the stored scan). FileName is only
// shown back to the owner. Data is what the server decides on from its first bytes.
type InvoiceUpload struct {
	ID       uuid.UUID
	FileName string
	Data     []byte
}

// InvoiceLineInput is one reviewed line. Kind is variant or ingredient and goes with ItemID; both empty leaves the line
// unmapped. Skip drops the line (a delivery fee, a note) from the purchase order.
type InvoiceLineInput struct {
	ID       uuid.UUID
	Name     string
	Qty      string
	Unit     string
	UnitCost int64
	Kind     string
	ItemID   uuid.UUID
	Skip     bool
}

// InvoiceReview replaces the working copy of a scan: its supplier, number, date and lines.
type InvoiceReview struct {
	SupplierID   uuid.NullUUID
	SupplierText string
	InvoiceNo    string
	InvoiceDate  *time.Time
	Lines        []InvoiceLineInput
}

// InvoiceConvert makes a draft purchase order from a reviewed scan. OrderID is the client's UUIDv7: sending it
// again returns the order already made.
type InvoiceConvert struct {
	OrderID      uuid.UUID
	OutletID     uuid.UUID
	ExpectedDate *time.Time
	Note         string
}

// InvoiceScans is the invoice part of the Service. Every method answers 409 module_not_active when the module is
// off; reading and mapping write nothing outside the scan, and only ConvertInvoice makes a (draft) purchase order.
type InvoiceScans interface {
	InvoiceConfig(ctx context.Context) InvoiceConfig
	UploadInvoice(ctx context.Context, businessID uuid.UUID, in InvoiceUpload, by Actor) (InvoiceScan, error)
	InvoiceScans(ctx context.Context, businessID uuid.UUID, status string, limit, offset int) ([]InvoiceScan, error)
	InvoiceScan(ctx context.Context, businessID, id uuid.UUID) (InvoiceScan, error)
	OpenInvoiceFile(ctx context.Context, businessID, id uuid.UUID, thumb bool) (platform.FileContent, error)
	ReviewInvoice(ctx context.Context, businessID, id uuid.UUID, in InvoiceReview) (InvoiceScan, error)
	ConvertInvoice(ctx context.Context, businessID, id uuid.UUID, in InvoiceConvert, outlets []uuid.UUID, by Actor) (InvoiceScan, Order, error)
	DiscardInvoice(ctx context.Context, businessID, id uuid.UUID) (InvoiceScan, error)
}

// Content types of an invoice upload.
const (
	TypePDF = "application/pdf"
)
