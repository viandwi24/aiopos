package marketplace

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/marketplace/api"
	"pos/api/internal/modules/marketplace/store"
	"pos/api/internal/platform/apperr"
)

// maxReportDays is the longest range of one report, like the core reports.
const maxReportDays = 366

// dayRange turns local days from..to (both included) into the half-open range [from, to+1 day) in UTC.
func dayRange(from, to string, loc *time.Location) (time.Time, time.Time, error) {
	f, err := time.ParseInLocation("2006-01-02", from, loc)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("from: tanggal harus YYYY-MM-DD")
	}
	t, err := time.ParseInLocation("2006-01-02", to, loc)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("to: tanggal harus YYYY-MM-DD")
	}
	if t.Before(f) {
		return time.Time{}, time.Time{}, fmt.Errorf("from setelah to")
	}
	end := t.AddDate(0, 0, 1)
	if end.Sub(f) > maxReportDays*24*time.Hour+2*time.Hour {
		return time.Time{}, time.Time{}, fmt.Errorf("rentang paling lama %d hari", maxReportDays)
	}
	return f.UTC(), end.UTC(), nil
}

// Report implements api.Service: "Penjualan per kanal" for the marketplace shops. Gross counts active orders by
// the day they were placed (local business day); a cancelled order is listed apart and is not in gross. The fee
// is the owner's own percent copied on each order, never a marketplace's rate.
func (s *Service) Report(ctx context.Context, businessID uuid.UUID, from, to string, outlets []uuid.UUID) (api.Report, error) {
	var out api.Report
	err := s.tx(ctx, businessID, false, func(ctx context.Context, tx pgx.Tx, q *store.Queries) error {
		tz, err := s.business.Timezone(ctx, tx)
		if err != nil {
			return err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return fmt.Errorf("business time zone %q: %w", tz, err)
		}
		f, t, err := dayRange(from, to, loc)
		if err != nil {
			return apperr.ErrBadRequest.WithDetail("%s", err.Error())
		}
		rows, err := q.ChannelReport(ctx, store.ChannelReportParams{BusinessID: businessID, FromTs: f, ToTs: t, OutletIds: outlets})
		if err != nil {
			return fmt.Errorf("marketplace report: %w", err)
		}
		out = api.Report{From: from, To: to, Timezone: tz, Rows: make([]api.ReportRow, 0, len(rows))}
		for _, r := range rows {
			row := api.ReportRow{
				ShopID: r.ShopID, ShopName: r.ShopName, OrderCount: r.OrderCount, Gross: r.Gross, CancelledCount: r.CancelledCount,
				CancelledTotal: r.CancelledTotal, FeeEstimate: r.FeeEstimate, Net: r.Gross - r.FeeEstimate,
			}
			out.Rows = append(out.Rows, row)
			out.Totals.OrderCount += row.OrderCount
			out.Totals.Gross += row.Gross
			out.Totals.CancelledCount += row.CancelledCount
			out.Totals.CancelledTotal += row.CancelledTotal
			out.Totals.FeeEstimate += row.FeeEstimate
			out.Totals.Net += row.Net
		}
		return nil
	})
	return out, err
}
