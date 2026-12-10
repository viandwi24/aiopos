package loyalty

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/modules/loyalty/store"
	"pos/api/internal/platform/apperr"
)

var _ api.Reports = (*Service)(nil)

// maxReportDays is the longest range of a loyalty report (the same as the sales reports).
const maxReportDays = 366

// reportRange resolves the local days first..last in the business time zone to [from, to) in UTC.
func reportRange(zone, first, last string) (tz string, from, to time.Time, err error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return zone, from, to, fmt.Errorf("business time zone %q: %w", zone, err)
	}
	f, err := time.ParseInLocation(dateOnly, first, loc)
	if err != nil {
		return zone, from, to, apperr.ErrBadRequest.WithDetail("from %q bukan tanggal YYYY-MM-DD", first)
	}
	l, err := time.ParseInLocation(dateOnly, last, loc)
	if err != nil {
		return zone, from, to, apperr.ErrBadRequest.WithDetail("to %q bukan tanggal YYYY-MM-DD", last)
	}
	if l.Before(f) {
		return zone, from, to, apperr.ErrBadRequest.WithDetail("from tidak boleh setelah to")
	}
	if l.After(f.AddDate(0, 0, maxReportDays-1)) {
		return zone, from, to, apperr.ErrBadRequest.WithDetail("rentang paling lama %d hari", maxReportDays)
	}
	return zone, f.UTC(), l.AddDate(0, 0, 1).UTC(), nil
}

// PointsReport implements api.Reports.
func (s *Service) PointsReport(ctx context.Context, businessID uuid.UUID, rq api.ReportQuery) (api.PointsReport, error) {
	out := api.PointsReport{From: rq.From, To: rq.To, Members: []api.PointsMemberRow{}}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		zone, err := q.BusinessTimezone(ctx, businessID)
		if err != nil {
			return fmt.Errorf("business time zone: %w", err)
		}
		tz, from, to, err := reportRange(zone, rq.From, rq.To)
		if err != nil {
			return err
		}
		out.Timezone = tz
		t, err := q.PointsTotals(ctx, store.PointsTotalsParams{BusinessID: businessID, FromTs: from, ToTs: to})
		if err != nil {
			return fmt.Errorf("points totals: %w", err)
		}
		out.Earned, out.Redeemed, out.Reversed, out.Restored, out.Adjusted = t.Earned, t.Redeemed, t.Reversed, t.Restored, t.Adjusted
		out.Net = t.Earned + t.Redeemed + t.Reversed + t.Restored + t.Adjusted
		rows, err := q.PointsByCustomer(ctx, store.PointsByCustomerParams{BusinessID: businessID, FromTs: from, ToTs: to})
		if err != nil {
			return fmt.Errorf("points by customer: %w", err)
		}
		for _, r := range rows {
			m := api.PointsMemberRow{
				CustomerID: r.CustomerID, Name: r.Name, Earned: r.Earned, Redeemed: r.Redeemed, Reversed: r.Reversed,
				Restored: r.Restored, Adjusted: r.Adjusted, Balance: r.Balance,
			}
			if r.Phone.Valid {
				p := r.Phone.String
				m.Phone = &p
			}
			m.Net = m.Earned + m.Redeemed + m.Reversed + m.Restored + m.Adjusted
			out.Members = append(out.Members, m)
		}
		o, err := q.PointsOutstanding(ctx, businessID)
		if err != nil {
			return fmt.Errorf("points outstanding: %w", err)
		}
		set, err := readSettings(ctx, q, businessID)
		if err != nil {
			return err
		}
		out.OutstandingPoints, out.OutstandingMembers, out.OutstandingValue = o.Points, o.Members, o.Points*set.RedeemValue
		return nil
	})
	return out, err
}

// PromoUsage implements api.Reports.
func (s *Service) PromoUsage(ctx context.Context, businessID uuid.UUID, rq api.ReportQuery) (api.PromoUsageReport, error) {
	out := api.PromoUsageReport{From: rq.From, To: rq.To, Promos: []api.PromoUsageRow{}}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		zone, err := q.BusinessTimezone(ctx, businessID)
		if err != nil {
			return fmt.Errorf("business time zone: %w", err)
		}
		tz, from, to, err := reportRange(zone, rq.From, rq.To)
		if err != nil {
			return err
		}
		out.Timezone = tz
		rows, err := q.PromoUsage(ctx, store.PromoUsageParams{BusinessID: businessID, FromTs: &from, ToTs: &to, OutletIds: rq.Outlets})
		if err != nil {
			return fmt.Errorf("promo usage: %w", err)
		}
		for _, r := range rows {
			row := api.PromoUsageRow{Name: r.Name, Archived: r.Archived, OrderCount: r.OrderCount, Discount: r.Discount, Sales: r.Sales}
			if r.HasPromo {
				id := r.PromoID
				row.PromoID = &id
			}
			out.Promos = append(out.Promos, row)
		}
		t, err := q.PromoUsageTotals(ctx, store.PromoUsageTotalsParams{BusinessID: businessID, FromTs: &from, ToTs: &to, OutletIds: rq.Outlets})
		if err != nil {
			return fmt.Errorf("promo usage totals: %w", err)
		}
		out.Totals = api.PromoUsageRow{Name: "Total", OrderCount: t.OrderCount, Discount: t.Discount, Sales: t.Sales}
		return nil
	})
	return out, err
}
