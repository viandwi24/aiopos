package commission

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/commission/api"
	"pos/api/internal/modules/commission/store"
	"pos/api/internal/platform/apperr"
)

// checkRange validates a report period of local dates and returns them parsed.
func checkRange(from, to string) (f, t pgtype.Date, err error) {
	if f, err = parseDay("from", from); err != nil {
		return
	}
	if t, err = parseDay("to", to); err != nil {
		return
	}
	if t.Time.Before(f.Time) {
		err = apperr.ErrBadRequest.WithDetail("Tanggal akhir tidak boleh sebelum tanggal mulai.")
		return
	}
	if t.Time.Sub(f.Time) > time.Duration(api.MaxRangeDays-1)*24*time.Hour {
		err = apperr.ErrBadRequest.WithDetail("Periode laporan paling lama %d hari.", api.MaxRangeDays)
	}
	return
}

// Report implements api.Service. A report counts ledger rows by the local day they happened on: a sale on
// the day it was closed, a refund on the day of the refund. Rows of every group, including ones that have
// since been archived or whose member was removed, are counted: the ledger is the record.
func (s *Service) Report(ctx context.Context, businessID uuid.UUID, q api.ReportQuery) (api.Report, error) {
	from, to, err := checkRange(q.From, q.To)
	if err != nil {
		return api.Report{}, err
	}
	var out api.Report
	err = s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, qs *store.Queries) error {
		tz, err := qs.Timezone(ctx, businessID)
		if err != nil {
			return fmt.Errorf("timezone: %w", err)
		}
		var member uuid.NullUUID
		if q.MembershipID != nil {
			member = uuid.NullUUID{UUID: *q.MembershipID, Valid: true}
		}
		rows, err := qs.ReportByStaff(ctx, store.ReportByStaffParams{
			BusinessID: businessID, FromDate: from, ToDate: to, OutletIds: q.Outlets, MembershipID: member,
		})
		if err != nil {
			return fmt.Errorf("report: %w", err)
		}
		out = api.Report{From: q.From, To: q.To, Timezone: tz, Rows: make([]api.ReportRow, 0, len(rows))}
		for _, r := range rows {
			out.Rows = append(out.Rows, api.ReportRow{
				MembershipID: r.MembershipID, StaffName: r.DisplayName, StaffRole: r.Role, OrderCount: r.OrderCount,
				SalesBase: r.SalesBase, RefundBase: r.RefundBase, Earned: r.Earned, TakenBack: r.TakenBack, Commission: r.Commission,
			})
			t := &out.Totals
			t.OrderCount += r.OrderCount
			t.SalesBase += r.SalesBase
			t.RefundBase += r.RefundBase
			t.Earned += r.Earned
			t.TakenBack += r.TakenBack
			t.Commission += r.Commission
		}
		if !q.Detail {
			return nil
		}
		det, err := qs.ReportDetail(ctx, store.ReportDetailParams{
			BusinessID: businessID, FromDate: from, ToDate: to, OutletIds: q.Outlets, MembershipID: member, MaxRows: api.MaxEntries + 1,
		})
		if err != nil {
			return fmt.Errorf("report detail: %w", err)
		}
		if len(det) > api.MaxEntries {
			det, out.EntriesTruncated = det[:api.MaxEntries], true
		}
		out.Entries = make([]api.Entry, 0, len(det))
		for _, d := range det {
			kind := "sale"
			if d.RefundID.Valid {
				kind = "refund"
			}
			out.Entries = append(out.Entries, api.Entry{
				ID: d.ID, Date: dayText(d.LocalDate), OccurredAt: d.OccurredAt, MembershipID: d.MembershipID, StaffName: d.DisplayName,
				OrderID: d.OrderID, OrderNumber: d.OrderNumber, Kind: kind, ProductName: d.ProductName,
				BaseAmount: d.BaseAmount, RateBP: d.RateBp, Amount: d.Amount,
			})
		}
		return nil
	})
	return out, err
}
