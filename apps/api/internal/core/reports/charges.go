package reports

// The tax and fee reports (PAR-16): per tax and per fee, what the sales of a range collected and what refunds gave
// back, with the net. Same orders, refunds and range rules as the other reports (api/charges.go).

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"

	"pos/api/internal/core/reports/api"
	"pos/api/internal/core/reports/store"
)

var _ api.ChargeReports = (*Service)(nil)

// Taxes implements api.ChargeReports.
func (s *Service) Taxes(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.ChargeReport, error) {
	out := api.ChargeReport{Rows: []api.ChargeRow{}}
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		sold, err := q.TaxSalesByTax(ctx, store.TaxSalesByTaxParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("tax sales: %w", err)
		}
		back, err := q.TaxRefundedByTax(ctx, store.TaxRefundedByTaxParams{BusinessID: businessID, FromTs: w.from, ToTs: w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("tax refunds: %w", err)
		}
		rows := map[string]*api.ChargeRow{}
		for _, r := range sold {
			row := &api.ChargeRow{Name: r.Name, OrderCount: r.OrderCount, Amount: r.Amount}
			if r.BaseKnown {
				base := r.Base
				row.Base = &base
			}
			if !r.RateMixed && r.RateBp != 0 {
				rate := r.RateBp
				row.RateBP = &rate
			}
			rows[r.Name] = row
		}
		for _, r := range back {
			row := rows[r.Name]
			if row == nil {
				row = &api.ChargeRow{Name: r.Name}
				rows[r.Name] = row
			}
			row.Refunded = r.Amount
		}
		out.Rows, out.Totals = collect(rows)
		return nil
	})
	out.Header = h
	return out, err
}

// Fees implements api.ChargeReports.
func (s *Service) Fees(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.ChargeReport, error) {
	out := api.ChargeReport{Rows: []api.ChargeRow{}}
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		sold, err := q.FeeSalesByFee(ctx, store.FeeSalesByFeeParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("fee sales: %w", err)
		}
		back, err := q.FeeRefundedByFee(ctx, store.FeeRefundedByFeeParams{BusinessID: businessID, FromTs: w.from, ToTs: w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("fee refunds: %w", err)
		}
		rows := map[string]*api.ChargeRow{}
		for _, r := range sold {
			rows[r.Name] = &api.ChargeRow{Name: r.Name, OrderCount: r.OrderCount, Amount: r.Amount}
		}
		for _, r := range back {
			row := rows[r.Name]
			if row == nil {
				row = &api.ChargeRow{Name: r.Name}
				rows[r.Name] = row
			}
			row.Refunded = r.Amount
		}
		out.Rows, out.Totals = collect(rows)
		return nil
	})
	out.Header = h
	return out, err
}

// collect sorts the rows by name, fills Net and adds up the totals.
func collect(rows map[string]*api.ChargeRow) ([]api.ChargeRow, api.ChargeRow) {
	list := make([]api.ChargeRow, 0, len(rows))
	var total api.ChargeRow
	for _, r := range rows {
		r.Net = r.Amount - r.Refunded
		list = append(list, *r)
		total.Amount += r.Amount
		total.Refunded += r.Refunded
		total.Net += r.Net
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, total
}

func chargeTables(kind string, r api.ChargeReport) []table {
	title, name := "Pajak", "Pajak"
	if kind == "fees" {
		title, name = "Biaya tambahan", "Biaya"
	}
	t := table{title: title, headers: []string{name, "Tarif (basis point)", "Pesanan", "Dasar", "Jumlah", "Refund", "Bersih"}}
	for _, row := range r.Rows {
		var rate, base any
		if row.RateBP != nil {
			rate = *row.RateBP
		}
		if row.Base != nil {
			base = *row.Base
		}
		t.rows = append(t.rows, []any{row.Name, rate, row.OrderCount, base, row.Amount, row.Refunded, row.Net})
	}
	t.rows = append(t.rows, []any{"Total", nil, nil, nil, r.Totals.Amount, r.Totals.Refunded, r.Totals.Net})
	return []table{t}
}

// ExportCharges implements api.ChargeReports: kind "taxes" or "fees".
func (s *Service) ExportCharges(ctx context.Context, businessID uuid.UUID, kind, format string, sq api.SalesQuery) (api.ExportFile, error) {
	format, err := exportFormat(format)
	if err != nil {
		return api.ExportFile{}, err
	}
	var r api.ChargeReport
	exempt := context.WithValue(ctx, historyExempt{}, true)
	if kind == "fees" {
		r, err = s.Fees(exempt, businessID, sq)
	} else {
		r, err = s.Taxes(exempt, businessID, sq)
	}
	if err != nil {
		return api.ExportFile{}, err
	}
	return renderTables(format, fmt.Sprintf("laporan-%s-%s-%s", kind, sq.From, sq.To), chargeTables(kind, r))
}
