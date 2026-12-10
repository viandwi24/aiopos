package purchasing

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/store"
	"pos/api/internal/platform/sheetfile"
	"pos/api/internal/platform/tenant"
)

// The purchasing report (PAR-13): per supplier, day or month, what was received (the total of the goods receipts, the
// same numbers the purchase list shows), what was sent back (sent returns), and the net of the two. Days are days of
// the business time zone, both ends included; a receipt counts on the day it was received, a return on the day it
// was sent. Hutang has no period: Owed is what is owed to each supplier now.

func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// Report implements api.Advanced.
func (s *Service) Report(ctx context.Context, businessID uuid.UUID, q api.ReportQuery) (api.Report, error) {
	var out api.Report
	err := s.read(ctx, businessID, func(tx pgx.Tx, st *store.Queries, _ map[string]bool) error {
		today, err := s.today(ctx, tx, businessID)
		if err != nil {
			return err
		}
		from, to := q.From, q.To
		if from.IsZero() {
			from = monthStart(today)
		}
		if to.IsZero() {
			to = today
		}
		from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
		to = time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
		group := q.GroupBy
		if group == "" {
			group = api.GroupSupplier
		}
		if group != api.GroupSupplier && group != api.GroupDay && group != api.GroupMonth {
			return api.ErrInvalidReport.WithDetail("Pengelompokan: pilih supplier, day, atau month.")
		}
		if to.Before(from) || to.Sub(from).Hours()/24 >= api.MaxReportDays {
			return api.ErrInvalidReport.WithDetail("Rentang tanggal paling lama %d hari dan tanggal akhir tidak boleh sebelum tanggal awal.", api.MaxReportDays)
		}
		tz, err := s.business.Timezone(tenant.WithBusiness(ctx, businessID), tx)
		if err != nil {
			return fmt.Errorf("purchasing: timezone: %w", err)
		}
		all, list := scopeArgs(q.Outlets)
		rec, err := st.ReportReceipts(ctx, store.ReportReceiptsParams{
			BusinessID: businessID, Tz: tz, AllOutlets: all, Outlets: list, SupplierID: nullPtr(q.SupplierID), FromDay: from, ToDay: to,
		})
		if err != nil {
			return fmt.Errorf("purchasing: report receipts: %w", err)
		}
		ret, err := st.ReportReturns(ctx, store.ReportReturnsParams{
			BusinessID: businessID, Tz: tz, AllOutlets: all, Outlets: list, SupplierID: nullPtr(q.SupplierID), FromDay: from, ToDay: to,
		})
		if err != nil {
			return fmt.Errorf("purchasing: report returns: %w", err)
		}
		owed, err := st.ReportSuppliersOwed(ctx, store.ReportSuppliersOwedParams{BusinessID: businessID, AllOutlets: all, Outlets: list})
		if err != nil {
			return fmt.Errorf("purchasing: report owed: %w", err)
		}
		owedBy := map[uuid.UUID]int64{}
		for _, o := range owed {
			owedBy[o.SupplierID] = o.Owed
		}

		rows := map[string]*api.ReportRow{}
		get := func(supplier uuid.UUID, name string, day time.Time) *api.ReportRow {
			var key, label string
			switch group {
			case api.GroupSupplier:
				key, label = supplier.String(), name
			case api.GroupDay:
				key = day.Format("2006-01-02")
				label = key
			default:
				key = day.Format("2006-01")
				label = key
			}
			r, ok := rows[key]
			if !ok {
				r = &api.ReportRow{Key: key, Label: label}
				if group == api.GroupSupplier {
					id := supplier
					r.SupplierID = &id
					o := owedBy[supplier]
					r.Owed = &o
				}
				rows[key] = r
			}
			return r
		}
		for _, r := range rec {
			row := get(r.SupplierID, r.SupplierName, r.Day)
			row.Receipts += r.Docs
			row.Purchased += r.Total
		}
		for _, r := range ret {
			row := get(r.SupplierID, r.SupplierName, r.Day)
			row.Returns += r.Docs
			row.Returned += r.Total
		}
		out = api.Report{From: from, To: to, GroupBy: group, Rows: make([]api.ReportRow, 0, len(rows))}
		seen := map[uuid.UUID]bool{}
		for _, r := range rows {
			r.Net = r.Purchased - r.Returned
			out.Rows = append(out.Rows, *r)
			out.Receipts += r.Receipts
			out.Purchased += r.Purchased
			out.Returns += r.Returns
			out.Returned += r.Returned
		}
		out.Net = out.Purchased - out.Returned
		// Owed counts each supplier of the report once, whatever the grouping.
		for _, r := range rec {
			if !seen[r.SupplierID] {
				seen[r.SupplierID] = true
				out.Owed += owedBy[r.SupplierID]
			}
		}
		for _, r := range ret {
			if !seen[r.SupplierID] {
				seen[r.SupplierID] = true
				out.Owed += owedBy[r.SupplierID]
			}
		}
		sort.Slice(out.Rows, func(i, j int) bool {
			a, b := out.Rows[i], out.Rows[j]
			if group == api.GroupSupplier {
				if a.Purchased != b.Purchased {
					return a.Purchased > b.Purchased
				}
				return a.Label < b.Label
			}
			return a.Key < b.Key
		})
		return nil
	})
	return out, err
}

// ExportReport implements api.Advanced.
func (s *Service) ExportReport(ctx context.Context, businessID uuid.UUID, q api.ReportQuery, format string) (api.File, error) {
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "csv" {
		return api.File{}, api.ErrInvalidFormat
	}
	rep, err := s.Report(ctx, businessID, q)
	if err != nil {
		return api.File{}, err
	}
	first := map[string]string{api.GroupSupplier: "supplier", api.GroupDay: "tanggal", api.GroupMonth: "bulan"}[rep.GroupBy]
	headers := []string{first, "penerimaan", "pembelian", "retur", "nilai retur", "bersih"}
	if rep.GroupBy == api.GroupSupplier {
		headers = append(headers, "hutang berjalan")
	}
	t := sheetfile.Table{Title: "Pembelian", Headers: headers}
	for _, r := range rep.Rows {
		row := []any{r.Label, r.Receipts, r.Purchased, r.Returns, r.Returned, r.Net}
		if r.Owed != nil {
			row = append(row, *r.Owed)
		}
		t.Rows = append(t.Rows, row)
	}
	total := []any{"Jumlah", rep.Receipts, rep.Purchased, rep.Returns, rep.Returned, rep.Net}
	if rep.GroupBy == api.GroupSupplier {
		total = append(total, rep.Owed)
	}
	t.Rows = append(t.Rows, total)
	data, ctype, err := encode(format, t)
	if err != nil {
		return api.File{}, err
	}
	name := fmt.Sprintf("laporan-pembelian-%s-%s.%s", rep.From.Format("2006-01-02"), rep.To.Format("2006-01-02"), format)
	return api.File{Data: data, ContentType: ctype, FileName: name}, nil
}

func nullPtr(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return nullID(*id)
}
