package onlineorders

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/onlineorders/api"
	"pos/api/internal/modules/onlineorders/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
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
	if end.Sub(f) > maxReportDays*24*time.Hour+2*time.Hour { // a long day on a DST change still fits
		return time.Time{}, time.Time{}, fmt.Errorf("rentang paling lama %d hari", maxReportDays)
	}
	return f.UTC(), end.UTC(), nil
}

// Report implements api.Service.
func (s *Service) Report(ctx context.Context, businessID uuid.UUID, from, to string, outlets []uuid.UUID) (api.Report, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Report
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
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
		rows, err := store.New(tx).ChannelReport(ctx, store.ChannelReportParams{BusinessID: businessID, FromTs: &f, ToTs: &t, OutletIds: outlets})
		if err != nil {
			return fmt.Errorf("channel report: %w", err)
		}
		out = api.Report{From: from, To: to, Timezone: tz, Rows: make([]api.ReportRow, 0, len(rows))}
		for _, r := range rows {
			row := api.ReportRow{
				ChannelID: r.ChannelID, ChannelName: r.ChannelName, OrderCount: r.OrderCount, Gross: r.Gross,
				Refunds: r.Refunds, CommissionEstimate: r.CommissionEstimate, Net: r.Gross - r.Refunds - r.CommissionEstimate,
			}
			out.Rows = append(out.Rows, row)
			out.Totals.OrderCount += row.OrderCount
			out.Totals.Gross += row.Gross
			out.Totals.Refunds += row.Refunds
			out.Totals.CommissionEstimate += row.CommissionEstimate
			out.Totals.Net += row.Net
		}
		return nil
	})
	return out, err
}
