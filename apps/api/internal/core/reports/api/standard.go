package api

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// The five standard reports (CORE-31), their export (US-132) and the owner's phone summary (CORE-32).
// Every report of a range counts the same orders as SalesSummary, so their totals reconcile:
// ProductReport.Totals and SalesSummary share gross, discounts, refunds, net and gross profit;
// PaymentReport.Totals.Amount is SalesSummary.TotalSales when every order was paid exactly;
// ShiftCashierReport.Totals shares OrderCount and TotalSales, and its RefundAmount is the money
// PaymentReport.Totals.Refunded gave back when the refunds paid out what the server computed.

// Header is the common head of a report of a range.
type Header struct {
	From, To         string
	Timezone         string
	DevicesNotSynced []string
}

// ProductRow is one variant as sold in one category (or, in Categories and Totals, a sum of them).
// NetSales = GrossSales - Discounts - Refunds - TaxInsidePrice. GrossProfit is nil when the caller
// may not see profit or no line of the row had a cost.
type ProductRow struct {
	VariantID, ProductID     uuid.UUID
	ProductName, VariantName string
	SKU                      string
	CategoryID               *uuid.UUID
	CategoryName             string
	Qty, RefundedQty         string // decimals, as Postgres sums them
	GrossSales, Discounts    int64
	Refunds, TaxInsidePrice  int64
	NetSales                 int64
	GrossProfit              *int64
	LinesWithoutCost         int64
}

// ProductReport is "Penjualan per produk".
type ProductReport struct {
	Header
	Variants   []ProductRow
	Categories []ProductRow
	Totals     ProductRow
}

// MethodRow is one payment method: payments of the counted orders, money back by refunds of the
// range, receivable settlements paid in the range.
type MethodRow struct {
	MethodCode, Name, Kind    string
	PaymentCount, Amount      int64
	RefundCount, Refunded     int64
	Net                       int64 // Amount - Refunded
	CollectedCount, Collected int64
}

// PaymentReport is "Per metode bayar".
type PaymentReport struct {
	Header
	Methods []MethodRow
	Totals  MethodRow
}

// ShiftRow is one shift opened in the range. ExpectedCash and Variance are nil for a caller without
// shift.view_expected (and while the shift is open).
type ShiftRow struct {
	ShiftID, OutletID         uuid.UUID
	OutletName, DeviceCode    string
	Status                    string
	OpenedByName              string
	ClosedByName              *string
	OpenedAt                  time.Time
	ClosedAt                  *time.Time
	OpeningCash               int64
	ExpectedCash, CountedCash *int64
	Variance                  *int64
	OrderCount, SalesTotal    int64
}

// CashierRow is one member: sales they closed, what they voided and refunded in the range.
type CashierRow struct {
	MemberID                           uuid.UUID
	Name                               string
	OrderCount, TotalSales             int64
	VoidCount, VoidedLines, VoidAmount int64
	RefundCount, RefundAmount          int64
}

// ShiftCashierReport is "Shift dan kasir".
type ShiftCashierReport struct {
	Header
	Shifts   []ShiftRow
	Cashiers []CashierRow
	Totals   CashierRow
}

// ReceivableRow is one customer's receivables made in the range, as they stand now.
type ReceivableRow struct {
	CustomerID              uuid.UUID
	Name                    string
	ReceivableCount         int64
	Total, Paid, WrittenOff int64
	Outstanding, Overdue    int64
	NextDueDate             *string // YYYY-MM-DD
	DaysOverdue             int64
}

// ReceivableReport is "Kasbon". AsOf is today in the business time zone.
type ReceivableReport struct {
	Header
	AsOf      string
	Customers []ReceivableRow
	Totals    ReceivableRow
}

// OwnerQuery asks for the owner's summary of one local day (empty: today).
type OwnerQuery struct {
	Date                     string
	Outlets                  []uuid.UUID
	ShowProfit, ShowExpected bool
	Basis                    string // "", BasisAccrual or BasisCash (PAR-23)
}

// DayFigures are the headline figures of one day.
type DayFigures struct {
	Date                 string
	NetSales, OrderCount int64
	AverageOrder         int64
	GrossProfit          *int64
}

// TopProduct is one of the best sellers of the day.
type TopProduct struct {
	VariantID                uuid.UUID
	ProductName, VariantName string
	Qty                      string
	NetSales                 int64
}

// LowStockItem is a variant at or under its minimum at an outlet.
type LowStockItem struct {
	VariantID                            uuid.UUID
	OutletName, ProductName, VariantName string
	OnHand, MinStock                     string
}

// LastShift is the shift closed last; Variance nil without shift.view_expected.
type LastShift struct {
	ShiftID                uuid.UUID
	OutletName, DeviceCode string
	ClosedAt               time.Time
	Variance               *int64
}

// DeviceSync is one active device and its last push.
type DeviceSync struct {
	Code, Name string
	LastSyncAt *time.Time
	Stale      bool
}

// OwnerOutletDay is one outlet's day in the owner summary (PKG-01).
type OwnerOutletDay struct {
	OutletID   uuid.UUID
	OutletName string
	NetSales   int64
	OrderCount int64
}

// OwnerSummary is the one screen of CORE-32.
type OwnerSummary struct {
	// Basis is accrual or cash (PAR-23); under cash the net sales of both days are the cash view.
	Basis string
	// ByOutlet is the day per outlet, only when more than one outlet is in the asked scope (PKG-01);
	// empty for a single-outlet business, so that screen shows nothing about outlets.
	ByOutlet            []OwnerOutletDay
	Date, Timezone      string
	Today, LastWeek     DayFigures
	TopProducts         []TopProduct
	LowStock            []LowStockItem
	ReceivablesDueCount int64
	ReceivablesDue      int64
	LastClosedShift     *LastShift
	Devices             []DeviceSync
	DevicesNotSynced    []string
}

// PaymentTotal is one payment method in an outlet comparison row.
type PaymentTotal struct {
	MethodCode, Name string
	Amount, Net      int64
}

// OutletComparisonRow is one outlet's figures for a range, in the terms of SalesSummary and
// PaymentReport; in OutletComparison.Totals the sum of all rows (OutletID nil).
type OutletComparisonRow struct {
	OutletID                                 *uuid.UUID
	OutletName                               string
	OrderCount                               int64
	GrossSales, Discounts, Refunds, NetSales int64
	Tax, ServiceCharge, TotalSales           int64
	AverageOrder                             int64
	GrossProfit                              *int64
	ReceivablesOutstanding                   int64
	Payments                                 []PaymentTotal
}

// OutletComparison is the per-outlet view of PKG-01. Its Totals equal the consolidated report of the
// same range and scope, because every row is computed by the same code for one outlet.
type OutletComparison struct {
	Header
	Outlets []OutletComparisonRow
	Totals  OutletComparisonRow
}

// Report names of the export (path segment of GET /v1/reports/{report}/export).
const (
	ReportSalesSummary   = "sales-summary"
	ReportSalesByProduct = "sales-by-product"
	ReportPaymentMethods = "payment-methods"
	ReportShiftsCashiers = "shifts-cashiers"
	ReportReceivables    = "receivables"
)

// ExportFile is a report written as a file.
type ExportFile struct {
	Data        []byte
	ContentType string
	FileName    string
}

// Standard reads the standard reports. A bad range is a 400 problem, like SalesSummary.
type Standard interface {
	SalesByProduct(ctx context.Context, businessID uuid.UUID, q SalesQuery) (ProductReport, error)
	PaymentMethods(ctx context.Context, businessID uuid.UUID, q SalesQuery) (PaymentReport, error)
	ShiftsCashiers(ctx context.Context, businessID uuid.UUID, q SalesQuery) (ShiftCashierReport, error)
	Receivables(ctx context.Context, businessID uuid.UUID, q SalesQuery) (ReceivableReport, error)
	OwnerSummary(ctx context.Context, businessID uuid.UUID, q OwnerQuery) (OwnerSummary, error)
	// OutletComparison puts the outlets in the caller's scope side by side for a range (PKG-01).
	OutletComparison(ctx context.Context, businessID uuid.UUID, q SalesQuery) (OutletComparison, error)
	// Export writes one report as .xlsx or .csv (format "" is xlsx). An unknown report or format is 400.
	Export(ctx context.Context, businessID uuid.UUID, report, format string, q SalesQuery) (ExportFile, error)
}

// Sorts of the customer report (PAR-04).
const (
	CustomerSortSpent       = "spent"
	CustomerSortOrders      = "orders"
	CustomerSortLastVisit   = "last_visit"
	CustomerSortOutstanding = "outstanding"
	CustomerSortName        = "name"
)

// CustomerQuery is a request for the customer report: the range and scope of SalesQuery, and a sort
// (empty: CustomerSortSpent).
type CustomerQuery struct {
	SalesQuery
	Sort string
}

// CustomerRow is one customer with a sale or a refund in the range. TotalSpent is the sum of the
// totals of their counted sales (the sum of `total` of GET /v1/orders?customer_id for the same
// orders); Refunds is what was paid back in the range, on the day of the refund; NetSpent is
// TotalSpent - Refunds. AverageOrder is TotalSpent / OrderCount rounded half up. LastVisit and
// Outstanding are as they stand now, inside the outlet scope. In Totals CustomerID is nil and
// LastVisit the latest of all rows.
type CustomerRow struct {
	CustomerID                    *uuid.UUID
	Name                          string
	Phone                         *string
	OrderCount                    int64
	TotalSpent, Refunds, NetSpent int64
	AverageOrder                  int64
	LastVisit                     *time.Time
	Outstanding                   int64
}

// CustomerReport is "Laporan pelanggan".
type CustomerReport struct {
	Header
	Sort      string
	Customers []CustomerRow
	Totals    CustomerRow
}

// CustomerReports reads the customer report and writes it as a file (format "" is xlsx).
type CustomerReports interface {
	Customers(ctx context.Context, businessID uuid.UUID, q CustomerQuery) (CustomerReport, error)
	ExportCustomers(ctx context.Context, businessID uuid.UUID, format string, q CustomerQuery) (ExportFile, error)
}
