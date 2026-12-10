package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/auth"
)

// Simple finance (PAR-03, docs/specs/finance.md): income and expenses outside a shift, and the reports
// that use them. Entries are money facts: never changed or deleted, a correction is a reversing entry.

// Kinds of a category and of an entry.
const (
	KindIncome  = "income"
	KindExpense = "expense"
)

// Report names of the two reports PAR-03 adds to Service.Export.
const (
	ReportProfitLoss = "profit-loss"
	ReportStockValue = "stock-value"
)

// Event announced for every entry written (a recorded entry and a reversal alike). Payload: entry_id,
// kind, category_id, amount, occurred_on, voids_entry_id (null for a plain entry), outlet_id.
const EventEntryRecorded = "finance.entry_recorded"

// MaxEntryAmount keeps an entry far inside int64 and any sum of entries too.
const MaxEntryAmount int64 = 1_000_000_000_000

// Category is a heading entries are filed under.
type Category struct {
	ID       uuid.UUID
	Name     string
	Kind     string
	Archived bool
}

// Entry is one row of the finance book. A reversal has VoidsEntryID set and the same kind, category,
// amount and day as the entry it cancels; its Note is the reason. VoidedByEntryID is set on an entry
// that has been reversed.
type Entry struct {
	ID              uuid.UUID
	OutletID        *uuid.UUID // nil: the whole business
	OutletName      string
	Kind            string
	CategoryID      uuid.UUID
	CategoryName    string
	Amount          int64
	OccurredOn      string // YYYY-MM-DD, business time zone
	Note            string
	CreatedBy       *Person
	VoidsEntryID    *uuid.UUID
	VoidedByEntryID *uuid.UUID
	CreatedAt       time.Time
}

// Actor is who writes: the membership that gets the audit line.
type Actor struct {
	MembershipID uuid.NullUUID
	// Scope limits the outlets the actor may record for or reverse; the zero value allows nothing.
	Scope auth.OutletScope
}

// EntryInput is a new entry. ID is a UUIDv7 made by the client; sending the same ID again returns the
// stored entry and writes nothing. The kind is the kind of the category.
type EntryInput struct {
	ID         uuid.UUID
	OutletID   *uuid.UUID // nil: the whole business (only for a caller whose scope is every outlet)
	CategoryID uuid.UUID
	Amount     int64
	OccurredOn string // YYYY-MM-DD, not later than today in the business time zone
	Note       string
}

// VoidInput reverses an entry. Reason is required (it becomes the note of the reversing entry).
type VoidInput struct {
	ID     uuid.UUID // id of the reversing entry, made by the client
	Reason string
}

// EntryQuery filters the list. Outlets follows SalesQuery.Outlets: nil keeps every entry, business-wide
// ones included; a list keeps only entries of those outlets.
type EntryQuery struct {
	Range      // both ends required for the list and the export
	Outlets    []uuid.UUID
	Kind       string // income or expense; empty: both
	CategoryID *uuid.UUID
	Cursor     string // next_cursor of the previous page
	Limit      int
}

// EntryPage is one page of entries, newest day first. NextCursor is empty on the last page.
type EntryPage struct {
	Items      []Entry
	NextCursor string
}

// CategoryTotal is the net of one category in a range: its entries minus their reversals.
type CategoryTotal struct {
	CategoryID   uuid.UUID
	CategoryName string
	Net          int64
	EntryCount   int64
}

// ProfitLoss is the simple profit and loss of a range of local days.
//
//	NetSales    the same figure as SalesSummary.NetSales
//	Cogs        cost of the lines sold that had a cost, minus the cost of those refunded (nil without ShowProfit)
//	GrossProfit the same figure as SalesSummary.GrossProfit and ProductReport.Totals (0 when no line had a
//	            cost; nil without ShowProfit)
//	SalesWithoutCost  net sales of lines that had no cost: counted in NetSales, not in Cogs or GrossProfit
//	            (NetSales - Cogs - GrossProfit), so an owner knows the gross profit is incomplete
//	OtherExpenses, OtherIncome  net of the entries of the range (entries minus reversals)
//	NetProfit   GrossProfit - OtherExpenses + OtherIncome (nil without ShowProfit)
type ProfitLoss struct {
	Header
	NetSales          int64
	Cogs              *int64
	GrossProfit       *int64
	SalesWithoutCost  *int64
	LinesWithoutCost  int64
	OtherExpenses     int64
	OtherIncome       int64
	NetProfit         *int64
	GrossProfitHidden string // ProfitHiddenPermission when the caller may not see profit; else empty
	Expenses          []CategoryTotal
	Income            []CategoryTotal
}

// StockValueRow is one tracked variant at one outlet. Cost and Value are nil without ShowProfit; a
// variant without a cost has HasCost false and counts for nothing in the total.
type StockValueRow struct {
	OutletID                 uuid.UUID
	OutletName               string
	VariantID, ProductID     uuid.UUID
	ProductName, VariantName string
	SKU                      string
	OnHand                   string // decimal, up to three places
	HasCost                  bool
	Cost                     *int64
	Value                    *int64 // OnHand x Cost, rounded half up; 0 without a cost
}

// StockValue is the value of the stock now: the sum of the rows.
type StockValue struct {
	AsOf                time.Time
	Rows                []StockValueRow
	Total               *int64
	VariantsWithoutCost int64
}

// Finance reads and writes the finance book of the business given and reports on it. Every method runs
// in a tenant transaction. Writes need the caller to pass finance.manage; reads report.view (HTTP layer).
type Finance interface {
	// Categories lists the categories, archived ones only with includeArchived.
	Categories(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]Category, error)
	// CreateCategory adds a category; a name already used (any kind) is a 409. The same id twice returns
	// the stored category.
	CreateCategory(ctx context.Context, businessID uuid.UUID, a Actor, id uuid.UUID, name, kind string) (Category, error)
	// Entries lists entries by their day (occurred_on).
	Entries(ctx context.Context, businessID uuid.UUID, q EntryQuery) (EntryPage, error)
	// RecordEntry writes an entry and announces EventEntryRecorded. 422 for a bad amount, day in the
	// future, archived or unknown category; 403 outlet_out_of_scope for an outlet the actor may not use.
	RecordEntry(ctx context.Context, businessID uuid.UUID, a Actor, in EntryInput) (Entry, error)
	// VoidEntry writes the reversing entry of id. 404 for an unknown id (or one outside the actor's scope);
	// 409 when the entry is itself a reversal or was reversed already.
	VoidEntry(ctx context.Context, businessID uuid.UUID, a Actor, id uuid.UUID, in VoidInput) (Entry, error)
	// ProfitLoss is the profit and loss of the range.
	ProfitLoss(ctx context.Context, businessID uuid.UUID, q SalesQuery) (ProfitLoss, error)
	// StockValue is the value of the stock of the outlets asked, now.
	StockValue(ctx context.Context, businessID uuid.UUID, q SalesQuery) (StockValue, error)
	// ExportEntries writes the entries of the range as .xlsx or .csv.
	ExportEntries(ctx context.Context, businessID uuid.UUID, format string, q EntryQuery) (ExportFile, error)
}
