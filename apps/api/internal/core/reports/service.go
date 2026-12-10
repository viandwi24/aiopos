// Package reports reads the figures the owner looks at from what tablets pushed (issue #150). It
// only reads: no report writes a row, and every query runs in a tenant read transaction.
package reports

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	billing "pos/api/internal/core/billing/api"
	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/core/reports/api"
	"pos/api/internal/core/reports/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Service implements api.Service.
type Service struct {
	run       *tenant.Runner
	business  platform.Business
	notSynced time.Duration
	now       func() time.Time
	plans     billing.Limits // nil: no history limit
}

var _ api.Service = (*Service)(nil)

// New returns the reader. business gives the time zone that decides which day a sale falls on.
func New(run *tenant.Runner, business platform.Business) *Service {
	return &Service{run: run, business: business, notSynced: api.DefaultNotSyncedAfter, now: time.Now}
}

// SetPlanLimits makes the report history limit of the plan (docs/specs/billing.md) apply to the report
// views. Report exports and the full data export are never limited.
func (s *Service) SetPlanLimits(l billing.Limits) { s.plans = l }

// historyExempt marks a call whose range the plan does not limit (an export of a report).
type historyExempt struct{}

// SetNotSyncedAfter changes how long without a push lists a device in DevicesNotSynced. Zero or
// negative keeps the default.
func (s *Service) SetNotSyncedAfter(d time.Duration) {
	if d > 0 {
		s.notSynced = d
	}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// SalesSummary implements api.Service.
func (s *Service) SalesSummary(ctx context.Context, businessID uuid.UUID, q api.SalesQuery) (api.SalesSummary, error) {
	var out api.SalesSummary
	if err := checkBasis(q.Basis); err != nil {
		return out, err
	}
	h, err := s.inRange(ctx, businessID, q.From, q.To, q.Outlets, func(ctx context.Context, st *store.Queries, w window) error {
		r, err := st.SalesTotals(ctx, store.SalesTotalsParams{
			BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: q.Outlets,
		})
		if err != nil {
			return fmt.Errorf("sales totals: %w", err)
		}
		out = api.SalesSummary{
			GrossSales: r.GrossSales, Discounts: r.Discounts, Refunds: r.Refunds,
			NetSales: r.GrossSales - r.Discounts - r.Refunds - r.TaxInsidePrice,
			Tax:      r.Tax, ServiceCharge: r.ServiceCharge, TotalSales: r.TotalSales,
			OrderCount: r.OrderCount, PaymentCount: r.PaymentCount,
		}
		if out.OrderCount > 0 {
			out.AverageOrder = (out.NetSales + out.OrderCount/2) / out.OrderCount
		}
		// Gross profit is the per-product report's total, so the two reports always agree.
		_, _, totals, err := productRows(ctx, st, businessID, w, q.Outlets, q.ShowProfit)
		if err != nil {
			return err
		}
		out.GrossProfit, out.LinesWithoutCost = totals.GrossProfit, totals.LinesWithoutCost
		switch {
		case !q.ShowProfit:
			out.GrossProfitHidden = api.ProfitHiddenPermission
		case out.GrossProfit == nil:
			out.GrossProfitHidden = api.ProfitHiddenMissingCost
		}
		out.Series, err = daySeries(ctx, st, businessID, w, q.Outlets)
		if err != nil {
			return err
		}
		out.Basis = api.BasisAccrual
		if q.Basis == api.BasisCash {
			return applyCashBasis(ctx, st, businessID, w, q.Outlets, &out)
		}
		return nil
	})
	out.From, out.To, out.Timezone, out.DevicesNotSynced = h.From, h.To, h.Timezone, h.DevicesNotSynced
	return out, err
}

// daySeries is the per-day net sales and order count of the window, one entry for every local day
// (zeros where nothing was sold or refunded), in the same terms as SalesTotals.
func daySeries(ctx context.Context, st *store.Queries, businessID uuid.UUID, w window, outlets []uuid.UUID) ([]api.DaySales, error) {
	rows, err := st.SalesDaily(ctx, store.SalesDailyParams{
		Tz: w.tz, BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: outlets,
	})
	if err != nil {
		return nil, fmt.Errorf("sales per day: %w", err)
	}
	byDay := make(map[string]store.SalesDailyRow, len(rows))
	for _, r := range rows {
		if r.Day.Valid {
			byDay[r.Day.Time.Format("2006-01-02")] = r
		}
	}
	first := w.from.In(w.loc)
	first = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)
	last := w.to.In(w.loc).Add(-time.Nanosecond)
	last = time.Date(last.Year(), last.Month(), last.Day(), 0, 0, 0, 0, time.UTC)
	out := make([]api.DaySales, 0, int(last.Sub(first).Hours()/24)+1)
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		r := byDay[key]
		out = append(out, api.DaySales{Date: key, NetSales: r.NetSales, OrderCount: r.OrderCount})
	}
	return out, nil
}

// dayRange is the UTC range [from, to) that covers the local days first..last, both included.
func dayRange(first, last string, loc *time.Location) (from, to time.Time, err error) {
	f, err := time.ParseInLocation("2006-01-02", first, loc)
	if err != nil {
		return from, to, fmt.Errorf("from %q bukan tanggal YYYY-MM-DD", first)
	}
	l, err := time.ParseInLocation("2006-01-02", last, loc)
	if err != nil {
		return from, to, fmt.Errorf("to %q bukan tanggal YYYY-MM-DD", last)
	}
	if l.Before(f) {
		return from, to, fmt.Errorf("from tidak boleh setelah to")
	}
	if l.After(f.AddDate(0, 0, api.MaxRangeDays-1)) {
		return from, to, fmt.Errorf("rentang paling lama %d hari", api.MaxRangeDays)
	}
	return f.UTC(), l.AddDate(0, 0, 1).UTC(), nil
}

// checkBasis accepts "", accrual and cash; anything else is a 400 problem.
func checkBasis(b string) error {
	switch b {
	case "", api.BasisAccrual, api.BasisCash:
		return nil
	}
	return apperr.ErrBadRequest.WithDetail("basis harus accrual atau cash")
}

// cashAdjust is what the cash basis changes in a window: the kasbon the sales of the window put on
// account (taken out) and the kasbon settlements paid in the window (added), in total and per local
// day ("2006-01-02").
func cashAdjust(ctx context.Context, st *store.Queries, businessID uuid.UUID, w window, outlets []uuid.UUID) (sold, collected int64, perDay map[string]int64, err error) {
	rows, err := st.CashBasisDaily(ctx, store.CashBasisDailyParams{
		Tz: w.tz, BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: outlets,
	})
	if err != nil {
		return 0, 0, nil, fmt.Errorf("cash basis: %w", err)
	}
	perDay = make(map[string]int64, len(rows))
	for _, r := range rows {
		sold += r.KasbonSold
		collected += r.Collected
		if r.Day.Valid {
			perDay[r.Day.Time.Format("2006-01-02")] = r.Collected - r.KasbonSold
		}
	}
	return sold, collected, perDay, nil
}

// applyCashBasis turns an accrual summary into the cash view: net sales, total sales and the series
// lose the kasbon of the range and gain its settlements. Counts, tax, discounts and profit stay.
func applyCashBasis(ctx context.Context, st *store.Queries, businessID uuid.UUID, w window, outlets []uuid.UUID, out *api.SalesSummary) error {
	sold, collected, perDay, err := cashAdjust(ctx, st, businessID, w, outlets)
	if err != nil {
		return err
	}
	out.Basis = api.BasisCash
	out.KasbonSold, out.KasbonCollected = sold, collected
	out.NetSales += collected - sold
	out.TotalSales += collected - sold
	if out.OrderCount > 0 {
		out.AverageOrder = (out.NetSales + out.OrderCount/2) / out.OrderCount
	}
	for i := range out.Series {
		out.Series[i].NetSales += perDay[out.Series[i].Date]
	}
	return nil
}
