// Package api is the public surface of the module finance.accounting (MOD-09 Akuntansi,
// docs/specs/modules/finance-accounting.md): what the HTTP layer may call. Everything else of the
// module stays internal (module-system.md section 5).
//
// Money is whole rupiah (int64). Nothing here is a float. A "date" is a calendar day in the
// business time zone, carried as a time.Time at 00:00 UTC.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "finance.accounting"

// Account types. Revenue, cogs and expense make the profit and loss; the rest make the balance sheet.
const (
	TypeAsset     = "asset"
	TypeLiability = "liability"
	TypeEquity    = "equity"
	TypeRevenue   = "revenue"
	TypeCOGS      = "cogs"
	TypeExpense   = "expense"
)

// Types lists the account types in the order a chart shows them.
var Types = []string{TypeAsset, TypeLiability, TypeEquity, TypeRevenue, TypeCOGS, TypeExpense}

// System keys: the accounts the posting rules use. The owner may rename them, never archive them.
const (
	KeyCash           = "cash"
	KeyBank           = "bank"
	KeyReceivable     = "receivable"
	KeyInventory      = "inventory"
	KeyPayable        = "payable"
	KeyTaxPayable     = "tax_payable"
	KeyServicePayable = "service_payable"
	KeyEquity         = "owner_equity"
	KeySales          = "sales"
	KeyDiscount       = "sales_discount"
	KeyReturns        = "sales_returns"
	KeyCOGS           = "cogs"
	KeyOpex           = "opex"
	KeyReturnLoss     = "return_loss"
	KeyBadDebt        = "bad_debt"
	KeyCashVariance   = "cash_variance"
	KeyRounding       = "rounding"
)

// Source types of an entry (accounting_entries.source_type).
const (
	SourceOrder             = "order"
	SourceRefund            = "refund"
	SourcePayment           = "payment"
	SourceCashMovement      = "cash_movement"
	SourceShiftClose        = "shift_close"
	SourceReceivablePayment = "receivable_payment"
	SourceReceivableWriteOf = "receivable_writeoff"
	SourcePurchaseReceipt   = "purchase_receipt"
	SourceSupplierPayment   = "supplier_payment"
	SourcePurchaseReturn    = "purchase_return"
	SourceEntry             = "entry"
	SourceManual            = "manual"
)

// Sources lists the source types a journal can be filtered by.
var Sources = []string{SourceOrder, SourceRefund, SourcePayment, SourceCashMovement, SourceShiftClose,
	SourceReceivablePayment, SourceReceivableWriteOf, SourcePurchaseReceipt, SourceSupplierPayment, SourcePurchaseReturn, SourceEntry, SourceManual}

// Entry kinds.
const (
	KindPost     = "post"
	KindReversal = "reversal"
)

// Reports that can be exported.
const (
	ReportJournal     = "journal"
	ReportLedger      = "ledger"
	ReportProfitLoss  = "profit-loss"
	ReportBalance     = "balance-sheet"
	ReportAccounts    = "accounts"
	MaxJournalPage    = 200
	MaxLedgerPage     = 500
	MaxManualLines    = 40
	MaxRangeDays      = 732
	BackfillBatchSize = 300
	// MaxPlug is the largest rounding difference (rupiah) an automatic entry may put on the rounding account
	// without being marked: an order rounds by half its rounding unit (at most Rp500 for a unit of Rp1.000).
	MaxPlug = 1000
)

// Errors. Codes are a contract: never rename.
var (
	ErrNotActive      = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNotFound       = apperr.New(apperr.KindNotFound, "not_found", "Tidak ditemukan")
	ErrCodeTaken      = apperr.New(apperr.KindConflict, "account_code_taken", "Kode akun sudah dipakai")
	ErrAccountID      = apperr.New(apperr.KindConflict, "account_id_taken", "ID akun sudah dipakai")
	ErrInvalidAccount = apperr.New(apperr.KindUnprocessable, "invalid_account", "Data akun tidak valid")
	ErrSystemAccount  = apperr.New(apperr.KindUnprocessable, "system_account", "Akun bawaan tidak bisa diarsipkan")
	ErrArchivedUsed   = apperr.New(apperr.KindUnprocessable, "account_archived", "Akun sudah diarsipkan")
	ErrInvalidEntry   = apperr.New(apperr.KindUnprocessable, "invalid_entry", "Jurnal tidak valid")
	ErrUnbalanced     = apperr.New(apperr.KindUnprocessable, "entry_unbalanced", "Debit dan kredit tidak sama")
	ErrEntryIDTaken   = apperr.New(apperr.KindConflict, "entry_id_taken", "ID jurnal sudah dipakai")
	ErrAlreadyRevered = apperr.New(apperr.KindConflict, "already_reversed", "Jurnal sudah dibalik")
	ErrIsReversal     = apperr.New(apperr.KindUnprocessable, "is_reversal", "Jurnal pembalik tidak bisa dibalik lagi")
	ErrBadRange       = apperr.New(apperr.KindBadRequest, "bad_range", "Rentang tanggal tidak valid")
)

// Actor is who writes a manual entry.
type Actor struct {
	MembershipID uuid.NullUUID
}

// Settings says since when the module records and whether past events were caught up.
type Settings struct {
	StartAt      time.Time
	BackfilledAt *time.Time
	Timezone     string
	AccountCount int
}

// Account is one account of the chart.
type Account struct {
	ID        uuid.UUID
	Code      string
	Name      string
	Type      string
	SystemKey string // empty for an account the owner added
	Archived  bool
}

// NewAccount adds an account; ID is a client UUIDv7.
type NewAccount struct {
	ID   uuid.UUID
	Code string
	Name string
	Type string
}

// AccountPatch changes an account; nil leaves a field as it is.
type AccountPatch struct {
	Code     *string
	Name     *string
	Archived *bool
}

// EntryLine is one line of an entry with its account.
type EntryLine struct {
	LineNo      int
	AccountID   uuid.UUID
	AccountCode string
	AccountName string
	Debit       int64
	Credit      int64
	Memo        string
}

// Entry is a journal entry. Debit equals Credit; both are the total of the entry.
type Entry struct {
	ID         uuid.UUID
	OutletID   uuid.NullUUID
	Date       time.Time
	OccurredAt time.Time
	SourceType string
	SourceID   uuid.UUID
	Kind       string
	ReversesID uuid.NullUUID
	Memo       string
	Total      int64
	Lines      []EntryLine
}

// JournalFilter narrows the journal. From and To are days, both included.
type JournalFilter struct {
	From, To   time.Time
	OutletID   *uuid.UUID
	AccountID  *uuid.UUID
	SourceType string
	Limit      int
	Offset     int
}

// JournalPage is a page of entries, newest first.
type JournalPage struct {
	Items []Entry
	Total int64
}

// ManualLine is one line of a manual entry: exactly one of Debit and Credit is above zero.
type ManualLine struct {
	AccountID uuid.UUID
	Debit     int64
	Credit    int64
	Memo      string
}

// ManualEntry is an entry the owner writes by hand (opening balance, a correction). ID is a client UUIDv7.
type ManualEntry struct {
	ID    uuid.UUID
	Date  time.Time
	Memo  string
	Lines []ManualLine
}

// LedgerLine is one line of one account with the running balance, on the account's natural side.
type LedgerLine struct {
	EntryID    uuid.UUID
	Date       time.Time
	SourceType string
	Kind       string
	Memo       string
	Debit      int64
	Credit     int64
	Balance    int64
}

// Ledger is the general ledger of one account for a range.
type Ledger struct {
	Account Account
	From    time.Time
	To      time.Time
	Opening int64
	Debit   int64
	Credit  int64
	Closing int64
	Total   int64 // lines in the range
	Lines   []LedgerLine
}

// ReportRow is an account with an amount on its natural side (revenue: credit minus debit; asset,
// cogs and expense: debit minus credit; liability and equity: credit minus debit).
type ReportRow struct {
	AccountID uuid.UUID
	Code      string
	Name      string
	SystemKey string
	Amount    int64
}

// ProfitLoss is the profit and loss of a range. NetSales is sales minus discounts minus returns:
// the figure that equals net_sales of the core sales summary.
type ProfitLoss struct {
	From, To      time.Time
	Revenue       []ReportRow
	TotalRevenue  int64
	NetSales      int64
	COGS          []ReportRow
	TotalCOGS     int64
	GrossProfit   int64
	Expenses      []ReportRow
	TotalExpenses int64
	NetProfit     int64
}

// BalanceSheet is the simple balance sheet at the end of a day. CurrentEarnings is the profit of
// every day up to AsOf, so assets always equal liabilities plus equity plus earnings.
type BalanceSheet struct {
	AsOf             time.Time
	Assets           []ReportRow
	TotalAssets      int64
	Liabilities      []ReportRow
	TotalLiabilities int64
	Equity           []ReportRow
	TotalEquity      int64
	CurrentEarnings  int64
	TotalLiabEquity  int64
	Balanced         bool
}

// BackfillResult says how much a backfill call journaled. More is true when the batch limit stopped it:
// call again until it is false.
type BackfillResult struct {
	Posted int
	More   bool
	Since  time.Time
}

// ExportFile is a generated file.
type ExportFile struct {
	Data        []byte
	ContentType string
	FileName    string
}

// ExportQuery says what to export.
type ExportQuery struct {
	Report    string
	Format    string // xlsx or csv
	From, To  time.Time
	AsOf      time.Time
	OutletID  *uuid.UUID
	AccountID *uuid.UUID
}

// Service is the admin side of the module. Every method answers 409 module_not_active while the module is off.
type Service interface {
	SyncService
	Settings(ctx context.Context, businessID uuid.UUID) (Settings, error)
	Accounts(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]Account, error)
	CreateAccount(ctx context.Context, businessID uuid.UUID, in NewAccount) (Account, error)
	UpdateAccount(ctx context.Context, businessID, id uuid.UUID, p AccountPatch) (Account, error)
	Journal(ctx context.Context, businessID uuid.UUID, f JournalFilter) (JournalPage, error)
	Ledger(ctx context.Context, businessID, accountID uuid.UUID, from, to time.Time, outlet *uuid.UUID, limit, offset int) (Ledger, error)
	ProfitLoss(ctx context.Context, businessID uuid.UUID, from, to time.Time, outlet *uuid.UUID) (ProfitLoss, error)
	BalanceSheet(ctx context.Context, businessID uuid.UUID, asOf time.Time, outlet *uuid.UUID) (BalanceSheet, error)
	// CreateManual writes a manual entry. The same ID sent again returns the same entry.
	CreateManual(ctx context.Context, businessID uuid.UUID, actor Actor, in ManualEntry) (Entry, error)
	// Reverse writes the entry that cancels another, once per entry.
	Reverse(ctx context.Context, businessID uuid.UUID, actor Actor, entryID uuid.UUID) (Entry, error)
	// Backfill journals what happened since the module started and has no entry yet (a batch per call).
	Backfill(ctx context.Context, businessID uuid.UUID) (BackfillResult, error)
	Export(ctx context.Context, businessID uuid.UUID, q ExportQuery) (ExportFile, error)
}
