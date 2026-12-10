package api

import (
	"context"

	"github.com/google/uuid"
)

// MdrRow is one method on one local day (or one method over the range, or the total): what the method took in,
// the MDR estimated from the owner's table, and what is left. UnratedAmount is the part of Gross that was taken
// on a day with no rate typed for the method: it counts in Gross and Net but adds no MDR.
type MdrRow struct {
	Date          string // YYYY-MM-DD; empty for per-method and total rows
	MethodCode    string
	MethodName    string
	PaymentCount  int64
	Gross         int64
	Mdr           int64
	Net           int64
	UnratedAmount int64
}

// MdrReport is the estimated MDR cost per method and per day. It is an estimate from the owner's own table
// (docs/specs/payments.md "MDR"): refunds do not give MDR back and the real settlement is on the bank's statement.
type MdrReport struct {
	Header
	Days    []MdrRow // per day and method, oldest day first
	Methods []MdrRow // per method over the range
	Totals  MdrRow
}

// Mdr is the MDR report (PAR-23).
type Mdr interface {
	MdrReport(ctx context.Context, businessID uuid.UUID, q SalesQuery) (MdrReport, error)
}
