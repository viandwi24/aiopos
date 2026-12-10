package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Reconciliation statuses (payment_reconciliation.status, docs/specs/payments.md PKG-03).
const (
	ReconMatched           = "matched"
	ReconAmountMismatch    = "amount_mismatch"
	ReconMissingInPOS      = "missing_in_pos"
	ReconMissingInProvider = "missing_in_provider"
	ReconUnsettled         = "unsettled" // not covered by an import yet: not settled, not a difference
)

// Import limits and sources.
const (
	MaxSettlementLines = 5000
	MaxSettlementBytes = 1 << 20
	SourceFile         = "file"
	SourcePull         = "pull"
	MaxReconPage       = 1000
	DefaultReconPage   = 100
)

// Audit actions of the settlement screens.
const (
	AuditSettlementImported  = "payment.settlement_imported"
	AuditReconciliationNoted = "payment.reconciliation_noted"
)

// Problem codes of PKG-03. Never rename one.
var (
	ErrSettlementInvalid  = apperr.New(apperr.KindUnprocessable, "settlement_invalid", "Data pencairan tidak valid")
	ErrPullUnsupported    = apperr.New(apperr.KindUnprocessable, "settlement_pull_unsupported", "Penyedia ini tidak bisa ditarik lewat API; unggah berkas pencairan")
	ErrReconNotFound      = apperr.New(apperr.KindNotFound, "reconciliation_not_found", "Transaksi tidak ditemukan di rekonsiliasi")
	ErrReconLinkInvalid   = apperr.New(apperr.KindUnprocessable, "reconciliation_link_invalid", "Tagihan, pembayaran, atau pesanan yang ditautkan tidak ada")
	ErrReconActorRequired = apperr.New(apperr.KindForbidden, "membership_required", "Hanya anggota usaha yang bisa melakukan ini")
)

// SettlementImport is a CSV file of one provider's settlement.
type SettlementImport struct {
	ProviderCode string
	Data         []byte
}

// SettlementPull asks the provider's adapter for its settlement of a date range (business time zone, inclusive).
type SettlementPull struct {
	ProviderCode string
	From, To     time.Time
}

// ImportResult says what an import changed. Conflicts name provider refs already stored with other numbers
// (kept as they were: a line is never overwritten).
type ImportResult struct {
	BatchID    *uuid.UUID
	Inserted   int
	Duplicates int
	Conflicts  []string
}

// Batch is one import.
type Batch struct {
	ID                   uuid.UUID
	ProviderCode, Source string
	PeriodFrom, PeriodTo time.Time
	LineCount            int
	GrossTotal, FeeTotal int64
	NetTotal             int64
	ImportedBy           uuid.UUID
	ImportedAt           time.Time
}

// ReconQuery filters the reconciliation list. From and To are calendar days of the business time zone.
type ReconQuery struct {
	ProviderCode, Status string
	From, To             *time.Time
	Limit, Offset        int
}

// ReconRow is one transaction as the POS and the provider see it. Amounts that a side does not have are nil.
type ReconRow struct {
	ProviderCode, ProviderRef string
	Status                    string
	EventAt                   time.Time
	SettlementDate            *time.Time
	POSAmount                 *int64
	ProviderGross             *int64
	ProviderFee               *int64
	ProviderNet               *int64
	IntentID, OrderID         *uuid.UUID
	OutletID, PaymentID       *uuid.UUID
	NoteCount                 int
	LastNote                  string
	LastNoteAt                *time.Time
}

// StatusSummary counts the rows of one status.
type StatusSummary struct {
	Status string
	Count  int64
	Amount int64
}

// ReconPage is a page of the list with the totals of the whole filter.
type ReconPage struct {
	Items   []ReconRow
	Total   int64
	Summary []StatusSummary
}

// SettlementDay is expected against received for one settlement date and provider.
type SettlementDay struct {
	ProviderCode   string
	SettlementDate time.Time
	Count          int64
	POSAmount      int64 // what the POS captured for these transactions (expected)
	Gross          int64 // what the provider says it took
	Fee            int64 // the provider's fee, from its data
	Net            int64 // what reaches the account
	Difference     int64 // Gross - POSAmount: positive when the provider took more than the POS knows
	Matched        int64
	AmountMismatch int64
	MissingInPOS   int64
}

// OpenItem is POS money no settlement line shows yet (unsettled) or surely should have (missing_in_provider).
type OpenItem struct {
	ProviderCode, Status string
	Count, Amount        int64
}

// SettlementReport is the "Laporan pencairan".
type SettlementReport struct {
	Days []SettlementDay
	Open []OpenItem
}

// NoteInput settles a mismatch with a note, optionally linked to the intent, payment or order it concerns.
type NoteInput struct {
	ID                        uuid.UUID
	ProviderCode, ProviderRef string
	Note                      string
	IntentID, PaymentID       *uuid.UUID
	OrderID                   *uuid.UUID
}

// Note is a stored settlement note.
type Note struct {
	ID                        uuid.UUID
	ProviderCode, ProviderRef string
	Status, Note              string
	CreatedBy                 uuid.UUID
	CreatedAt                 time.Time
}

// File is a generated export.
type File struct {
	Data        []byte
	ContentType string
	FileName    string
}

// Reconciliation is the settlement import, the match against the POS and its reports (PKG-03).
type Reconciliation interface {
	ImportCSV(ctx context.Context, businessID uuid.UUID, in SettlementImport, by Actor) (ImportResult, error)
	Pull(ctx context.Context, businessID uuid.UUID, in SettlementPull, by Actor) (ImportResult, error)
	Batches(ctx context.Context, businessID uuid.UUID, providerCode string) ([]Batch, error)
	// Reconcile lists the matched transactions with the summary of the whole filter.
	Reconcile(ctx context.Context, businessID uuid.UUID, q ReconQuery) (ReconPage, error)
	Report(ctx context.Context, businessID uuid.UUID, providerCode string, from, to *time.Time) (SettlementReport, error)
	AddNote(ctx context.Context, businessID uuid.UUID, in NoteInput, by Actor) (Note, error)
	// Export writes report "reconciliation" or "settlement" as xlsx or csv (format empty: xlsx).
	Export(ctx context.Context, businessID uuid.UUID, report, format string, q ReconQuery) (File, error)
}
