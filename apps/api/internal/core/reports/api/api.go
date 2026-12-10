// Package api is the public surface of the reports domain (issue #150): what the HTTP layer calls.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// MaxRangeDays is the longest range one summary may cover (both ends included).
const MaxRangeDays = 366

// DefaultNotSyncedAfter is how long an active device may go without a push before a summary that
// may hold its sales lists it in DevicesNotSynced (CORE-32: "lebih dari 15 menit"). Assumed, to be
// confirmed; the server can set another value with Service.SetNotSyncedAfter.
const DefaultNotSyncedAfter = 15 * time.Minute

// SalesQuery is a request for the sales summary.
type SalesQuery struct {
	From string // YYYY-MM-DD in the business time zone, first day
	To   string // YYYY-MM-DD in the business time zone, last day (included)
	// Outlets limits the summary to these outlets. Nil adds up every outlet; an empty, non-nil list
	// matches none. It is the shape auth.OutletScope.Filter returns, so a caller passes its scope as is.
	Outlets []uuid.UUID
	// ShowProfit lets gross profit through (report.view_profit); ShowExpected the expected cash and
	// variance of shifts (shift.view_expected). Without them those figures are nil, not refused.
	ShowProfit, ShowExpected bool
	// Basis is "" or BasisAccrual (a sale counts when closed, as always) or BasisCash: the kasbon part
	// of the sales of the range is taken out and the settlements paid in the range are added (PAR-23).
	Basis string
}

// Bases of the sales summary and the owner summary.
const (
	BasisAccrual = "accrual"
	BasisCash    = "cash"
)

// SalesSummary is what the server holds for completed sales in a range of local days. A sale counts
// on the day it was closed on the tablet (orders.closed_at), in the time zone of the business.
//
// All figures are whole rupiah. Limits of v1 (docs/specs/reports.md):
//   - only status "paid" (later refunded or not) counts; a voided order never does. Refunds are the
//     values of the refund lines of the range (without the tax inside the price), on the refund's day;
//   - NetSales is GrossSales minus Discounts minus Refunds, and minus the tax that is inside the
//     prices of orders in "price includes tax" mode. It leaves out service charge and rounding;
//   - TotalSales is what the customers owed: the order totals with service, tax and rounding.
type SalesSummary struct {
	From, To                                 string
	Timezone                                 string
	GrossSales, Discounts, Refunds, NetSales int64
	Tax, ServiceCharge, TotalSales           int64
	OrderCount, PaymentCount                 int64
	AverageOrder                             int64 // NetSales / OrderCount, rounded half up; 0 without orders
	// GrossProfit is the net value of the lines with a cost minus that cost (a refund takes both back),
	// the same figure as ProductReport.Totals. Nil without ShowProfit or when no line had a cost.
	GrossProfit      *int64
	LinesWithoutCost int64
	// GrossProfitHidden says why GrossProfit is nil: ProfitHiddenPermission without ShowProfit,
	// ProfitHiddenMissingCost when no counted line had a cost. Empty when GrossProfit is set.
	GrossProfitHidden string
	// Basis echoes the basis of the figures. Under BasisCash, NetSales and TotalSales (and the series)
	// are the accrual figures minus KasbonSold plus KasbonCollected; both are zero under accrual.
	Basis                       string
	KasbonSold, KasbonCollected int64
	// Series has one entry per local day of the range, from first to last, zeros on days without
	// sales or refunds. Its NetSales and OrderCount add up to the summary's.
	Series []DaySales
	// DevicesNotSynced are the active devices of the counted outlets whose last push is older than
	// the warning delay and earlier than the end of the range: they may still hold sales of it.
	// Written "{outlet code}-{device code}" (KMG-K1) like the start of a receipt number, sorted.
	DevicesNotSynced []string
}

// Reasons a gross profit is hidden (SalesSummary.GrossProfitHidden). A contract: never rename.
const (
	ProfitHiddenPermission  = "permission"
	ProfitHiddenMissingCost = "missing_cost"
)

// DaySales is one local day of the sales summary series.
type DaySales struct {
	Date       string // YYYY-MM-DD in the business time zone
	NetSales   int64
	OrderCount int64
}

// Service reads reports of the business in ctx.
type Service interface {
	// SalesSummary returns the figures of the range. A bad date, from after to, or a range longer than
	// MaxRangeDays is a 400 problem.
	SalesSummary(ctx context.Context, businessID uuid.UUID, q SalesQuery) (SalesSummary, error)
	// History: shifts and transactions (US-093, US-102).
	History
	// Standard: the other standard reports, export and the owner summary (CORE-31, CORE-32, US-132).
	Standard
	// Finance: simple income and expenses, profit and loss, stock value (PAR-03).
	Finance
}

// Pages of the owner lists (shifts, orders): DefaultPage rows unless asked otherwise, at most MaxPage
// (api-conventions.md section 6).
const (
	DefaultPage = 50
	MaxPage     = 200
)

// Range is an optional range of local days in the business time zone, both ends included. Empty
// From or To leaves that end open.
type Range struct {
	From, To string // YYYY-MM-DD
}

// ShiftQuery filters the shift list (US-093). Outlets follows SalesQuery.Outlets. MemberID, when
// set, keeps only the shifts that person opened or closed (report.view_own_shift).
type ShiftQuery struct {
	Range
	Outlets  []uuid.UUID
	Status   string // open, closed, conflict; empty: all
	DeviceID *uuid.UUID
	MemberID *uuid.UUID
	After    *uuid.UUID // next_cursor of the previous page
	Limit    int
}

// Person is a member as a report names them.
type Person struct {
	ID   uuid.UUID
	Name string
}

// Shift is one shift in the owner's list. The expected cash and the variance are the figures stored
// when the shift was closed (nil while open); the HTTP layer hides them from a caller without
// shift.view_expected.
type Shift struct {
	ID                     uuid.UUID
	OutletID               uuid.UUID
	OutletName             string
	DeviceID               uuid.UUID
	DeviceCode, DeviceName string
	Status                 string // open, closed, conflict
	ReviewCode             string
	OpenedBy               Person
	OpenedAt               time.Time
	OpeningCash            int64
	ClosedBy               *Person
	ClosedAt               *time.Time
	CountedCash            *int64
	ExpectedCash           *int64
	Variance               *int64
	NoteRequired           bool
	CloseNote              string
}

// ShiftPage is one page of shifts, newest first. NextCursor is nil on the last page.
type ShiftPage struct {
	Items      []Shift
	NextCursor *uuid.UUID
}

// CashBreakdown is "kas seharusnya" per component (CORE-25 rule 5), summed now from the rows.
type CashBreakdown struct {
	OpeningCash, CashSales, ReceivableCash, PayIn, PayOut, RefundsCash int64
}

// Expected is opening + cash sales + receivable cash + pay in - pay out - cash refunds.
func (b CashBreakdown) Expected() int64 {
	return b.OpeningCash + b.CashSales + b.ReceivableCash + b.PayIn - b.PayOut - b.RefundsCash
}

// CashMovement is one pay in, pay out or no-sale drawer opening of a shift.
type CashMovement struct {
	ID         uuid.UUID
	Kind       string
	Amount     int64
	Category   string
	Note       string
	CreatedBy  Person
	ApprovedBy *Person
	CreatedAt  time.Time
}

// MethodTotal is the captured payments of one method.
type MethodTotal struct {
	Method string
	Count  int64
	Amount int64
}

// ShiftDetail is one shift with its cash reconciliation. For an open shift ExpectedCash is the
// expected cash now; for a closed one it stays what the server stored at close, and Breakdown is
// summed again now (a payment that arrived after the close shows in Breakdown, not in ExpectedCash).
type ShiftDetail struct {
	Shift
	Breakdown CashBreakdown
	Movements []CashMovement
	Payments  []MethodTotal // payments of sales, per method
	// ReceivableRepayments are kasbon repayments taken in the shift, per method; their cash is
	// Breakdown.ReceivableCash, the cash of Payments is Breakdown.CashSales.
	ReceivableRepayments []MethodTotal
	OrderCount           int64
	SalesTotal           int64
	VoidCount            int64
}

// OrderQuery filters the transaction history (US-102). Number is a part of the receipt number,
// Customer a part of the customer's name, Total an exact total in rupiah.
type OrderQuery struct {
	Range
	Outlets   []uuid.UUID
	Status    string
	ShiftID   *uuid.UUID
	DeviceID  *uuid.UUID
	CreatedBy *uuid.UUID
	MemberID  *uuid.UUID // only orders of shifts this person opened or closed
	Number    string
	Customer  string
	// CustomerID: only the orders of this customer (the customer page links here).
	CustomerID *uuid.UUID
	Total      *int64
	After      *uuid.UUID
	Limit      int
}

// Order is one transaction in the history list.
type Order struct {
	ID                              uuid.UUID
	Number                          string
	OutletID                        uuid.UUID
	OutletName                      string
	DeviceID                        uuid.UUID
	DeviceCode                      string
	ShiftID                         *uuid.UUID
	Status                          string
	OrderType, Label                string
	CustomerID                      *uuid.UUID
	CustomerName                    string
	Total, PaidTotal, RefundedTotal int64
	TotalMismatch                   bool
	CreatedBy                       Person
	CreatedAt                       time.Time
	ClosedAt                        *time.Time
	LineCount                       int64
}

// OrderPage is one page of the history, newest first.
type OrderPage struct {
	Items      []Order
	NextCursor *uuid.UUID
}

// OrderLine is a line as sold (voided lines included, with who voided and who approved).
type OrderLine struct {
	ID                                      uuid.UUID
	ProductName, VariantName                string
	Qty                                     string // decimal, up to three places
	UnitPrice, ModifiersTotal               int64
	Modifiers                               []byte // JSON array as stored
	Gross, LineDiscount, OrderDiscountAlloc int64
	Net, TaxAlloc                           int64
	Note                                    string
	Status                                  string
	VoidedBy, VoidApprovedBy                *Person
	VoidReason                              string
	VoidReasonNote                          string // free text; required for reason "other"
	VoidedAt                                *time.Time
	CreatedAt                               time.Time
}

// OrderDiscount is a discount on the order or on one line, with who gave and who approved it.
type OrderDiscount struct {
	ID         uuid.UUID
	LineID     *uuid.UUID
	Kind       string
	Value      int64
	Amount     int64
	Reason     string
	CreatedBy  Person
	ApprovedBy *Person
	CreatedAt  time.Time
}

// OrderPayment is one payment of the order.
type OrderPayment struct {
	ID                  uuid.UUID
	Method, Status      string
	Amount              int64
	Tendered, ChangeDue *int64
	Reference           string
	ShiftID             *uuid.UUID
	CreatedBy           *Person
	CreatedAt           time.Time
}

// OrderRefund is one refund of the order; refunds always name an approver (or the actor with the right).
type OrderRefund struct {
	ID         uuid.UUID
	Reason     string
	ReasonNote string
	Restock    bool
	Total      int64
	// How Total is made (data-model.md section 4.3): lines, service charge, tax (added on top unless
	// the order's prices include it), and rounding on the refund that completes the order.
	LinesAmount, ServiceCharge, Tax, Rounding int64
	ShiftID                                   *uuid.UUID
	CreatedBy                                 Person
	ApprovedBy                                Person
	CreatedAt                                 time.Time
	Payments                                  []byte // JSON array: method_code, amount, manual, reference
	Lines                                     []byte // JSON array: order_line_id, qty, amount, tax_amount
}

// OrderDetail is one transaction with everything CORE-34 rule 2 shows: lines, payments, refunds,
// who acted and who approved.
type OrderDetail struct {
	Order
	DeviceName                                  string
	Channel                                     string
	TaxRateBP, ServiceChargeBP                  int32
	TaxInclusive                                bool
	Subtotal, DiscountTotal, ServiceChargeTotal int64
	TaxTotal, Rounding                          int64
	ClosedBy, VoidedBy, VoidApprovedBy          *Person
	VoidReason                                  string
	VoidReasonNote                              string
	VoidedAt                                    *time.Time
	OwnShift                                    bool // the MemberID asked opened or closed its shift
	Lines                                       []OrderLine
	Discounts                                   []OrderDiscount
	Payments                                    []OrderPayment
	Refunds                                     []OrderRefund
}

// History reads shifts and transactions for the owner (US-093, US-102). Every method reads the
// business given, inside a tenant read transaction; the caller narrows outlets and people with its
// scope. An unknown id is a 404 problem.
type History interface {
	ListShifts(ctx context.Context, businessID uuid.UUID, q ShiftQuery) (ShiftPage, error)
	GetShift(ctx context.Context, businessID, id uuid.UUID) (ShiftDetail, error)
	ListOrders(ctx context.Context, businessID uuid.UUID, q OrderQuery) (OrderPage, error)
	// GetOrder reads one order; member, when set, fills OrderDetail.OwnShift.
	GetOrder(ctx context.Context, businessID, id uuid.UUID, member *uuid.UUID) (OrderDetail, error)
}
