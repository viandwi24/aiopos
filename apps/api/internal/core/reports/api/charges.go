package api

import (
	"context"

	"github.com/google/uuid"
)

// The tax and fee reports (PAR-16). Like every report of a range they count the orders SalesSummary counts, and
// refunds on the day they were made, so Totals.Tax of the tax report is SalesSummary.Tax and the net of both reports
// is what the business owes (taxes) or earned (fees) over the range.

// ChargeRow is one tax or one fee. Base is nil when some order did not record the base of its tax (an order with a
// single tax, made before several taxes existed); RateBP is nil for a fee, and for a tax whose rate changed in the range.
type ChargeRow struct {
	Name       string
	RateBP     *int64
	OrderCount int64
	Base       *int64
	Amount     int64 // collected on the sales of the range
	Refunded   int64 // given back by the refunds of the range
	Net        int64 // Amount - Refunded
}

// ChargeReport is the tax report or the fee report.
type ChargeReport struct {
	Header
	Rows   []ChargeRow
	Totals ChargeRow
}

// ChargeReports is implemented by the reports service next to ExtraReports.
type ChargeReports interface {
	Taxes(ctx context.Context, businessID uuid.UUID, q SalesQuery) (ChargeReport, error)
	Fees(ctx context.Context, businessID uuid.UUID, q SalesQuery) (ChargeReport, error)
	ExportCharges(ctx context.Context, businessID uuid.UUID, kind, format string, q SalesQuery) (ExportFile, error)
}
