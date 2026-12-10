package api

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// The extra reports (PAR-08): sales by category, refunds and voids, visitors. Like every report of a
// range they count the orders SalesSummary counts, so they reconcile with it:
//   - CategoryReport.Totals is ProductReport.Totals (and so SalesSummary's gross, discounts, refunds, net);
//   - VoidRefundReport totals equal ShiftCashierReport.Totals (counts, RefundAmount, VoidAmount), and
//     RefundItemsValue is SalesSummary.Refunds;
//   - VisitorReport.Totals has SalesSummary's OrderCount and TotalSales.

// CategoryReport is "Penjualan per kategori": the per-category rows of the per-product report.
type CategoryReport struct {
	Header
	Categories []ProductRow
	Totals     ProductRow
}

// Kinds of VoidRefundEntry.
const (
	EntryRefund    = "refund"     // money given back for a paid order
	EntryVoidOrder = "void_order" // an open order voided whole
	EntryVoidLine  = "void_line"  // some lines of an open order voided
)

// VoidRefundItem is one line of an entry.
type VoidRefundItem struct {
	ProductName, VariantName string
	Qty                      string // decimal
	Amount                   int64  // gross of a voided line; the refunded amount of a refund line
}

// VoidRefundEntry is one refund, one voided order or one voided line. Amount is the money back
// (refunds.total) for a refund, and the gross of the voided lines for a void.
type VoidRefundEntry struct {
	Kind         string
	ID           uuid.UUID // refund id, order id (void_order) or line id (void_line)
	OrderID      uuid.UUID
	OrderNumber  string
	OccurredAt   time.Time
	OutletID     uuid.UUID
	OutletName   string
	Amount       int64
	ItemsValue   int64 // refunds only: value of the lines without the tax inside the price
	ReasonCode   string
	ReasonNote   string
	ActorID      *uuid.UUID
	ActorName    string
	ApproverID   *uuid.UUID
	ApproverName string
	Items        []VoidRefundItem
}

// ReasonRow sums the entries of one kind with one reason code.
type ReasonRow struct {
	Kind, ReasonCode string
	Count, Amount    int64
}

// ActorRow sums what one member refunded and voided.
type ActorRow struct {
	MemberID                      uuid.UUID
	Name                          string
	RefundCount, RefundAmount     int64
	VoidOrderCount, VoidLineCount int64
	VoidAmount                    int64
}

// VoidRefundTotals are the sums of a VoidRefundReport. They match ShiftCashierReport.Totals:
// RefundCount, RefundAmount, VoidOrderCount (VoidCount there), VoidLineCount (VoidedLines), VoidAmount.
type VoidRefundTotals struct {
	RefundCount, RefundAmount, RefundItemsValue int64
	VoidOrderCount, VoidLineCount, VoidAmount   int64
}

// VoidRefundReport is "Refund dan batal".
type VoidRefundReport struct {
	Header
	Entries  []VoidRefundEntry // newest first
	ByReason []ReasonRow
	ByActor  []ActorRow
	Totals   VoidRefundTotals
}

// Groupings of the visitor report.
const (
	VisitorByHour    = "hour"
	VisitorByWeekday = "weekday"
	VisitorByDay     = "day"
	VisitorByMonth   = "month"
)

// VisitorQuery asks for the visitor report. Group "" is hour.
type VisitorQuery struct {
	SalesQuery
	Group string
}

// VisitorRow is one bucket. Key is "00".."23" (hour), "1".."7" (weekday, ISO: 1 = Monday), YYYY-MM-DD
// (day) or YYYY-MM (month), in the business time zone. AverageOrder is TotalSales / OrderCount, rounded.
type VisitorRow struct {
	Key                    string
	OrderCount, TotalSales int64
	AverageOrder           int64
}

// VisitorReport is "Pengunjung": paid orders per bucket. Every bucket of the grouping that lies in the
// range is present (zeros included). Peak is the key of the bucket with the most orders (the earlier
// one on a tie), empty when there is no order.
type VisitorReport struct {
	Header
	Group  string
	Rows   []VisitorRow
	Totals VisitorRow
	Peak   string
}

// ExtraReports reads the extra reports and writes them as a file (format "" is xlsx).
type ExtraReports interface {
	SalesByCategory(ctx context.Context, businessID uuid.UUID, q SalesQuery) (CategoryReport, error)
	VoidsRefunds(ctx context.Context, businessID uuid.UUID, q SalesQuery) (VoidRefundReport, error)
	Visitors(ctx context.Context, businessID uuid.UUID, q VisitorQuery) (VisitorReport, error)
	ExportSalesByCategory(ctx context.Context, businessID uuid.UUID, format string, q SalesQuery) (ExportFile, error)
	ExportVoidsRefunds(ctx context.Context, businessID uuid.UUID, format string, q SalesQuery) (ExportFile, error)
	ExportVisitors(ctx context.Context, businessID uuid.UUID, format string, q VisitorQuery) (ExportFile, error)
}

// Table is one sheet of an exported report: a cell is a string, an int64 or nil. Modules that read
// their own report (loyalty) hand their tables to TableRenderer, so every export looks alike.
type Table struct {
	Title   string
	Headers []string
	Rows    [][]any
}

// TableRenderer writes tables as one file; format "" is xlsx, otherwise xlsx or csv. name is the file
// name without its extension.
type TableRenderer interface {
	Render(format, name string, tables []Table) (ExportFile, error)
}
