package reports

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"pos/api/internal/core/reports/api"
	"pos/api/internal/core/reports/store"
)

// Multi-outlet views (PKG-01, docs/specs/reports.md "Beberapa outlet"). No new money math: each row is
// the existing report asked for one outlet, so the rows add up to the consolidated report.

// OutletComparison implements api.Standard.
func (s *Service) OutletComparison(ctx context.Context, businessID uuid.UUID, q api.SalesQuery) (api.OutletComparison, error) {
	var outlets []store.ReportOutletsRow
	h, err := s.inRange(ctx, businessID, q.From, q.To, q.Outlets, func(ctx context.Context, st *store.Queries, w window) (err error) {
		outlets, err = st.ReportOutlets(ctx, store.ReportOutletsParams{BusinessID: businessID, OutletIds: q.Outlets})
		return err
	})
	out := api.OutletComparison{Header: h, Outlets: []api.OutletComparisonRow{}}
	if err != nil {
		return out, err
	}
	var profit *int64
	merged := map[string]*api.PaymentTotal{}
	var order []string
	for _, o := range outlets {
		oq := api.SalesQuery{From: q.From, To: q.To, Outlets: []uuid.UUID{o.ID}, ShowProfit: q.ShowProfit, ShowExpected: q.ShowExpected}
		sum, err := s.SalesSummary(ctx, businessID, oq)
		if err != nil {
			return out, err
		}
		pay, err := s.PaymentMethods(ctx, businessID, oq)
		if err != nil {
			return out, err
		}
		rec, err := s.Receivables(ctx, businessID, oq)
		if err != nil {
			return out, err
		}
		id := o.ID
		row := api.OutletComparisonRow{
			OutletID: &id, OutletName: o.Name, OrderCount: sum.OrderCount, GrossSales: sum.GrossSales, Discounts: sum.Discounts,
			Refunds: sum.Refunds, NetSales: sum.NetSales, Tax: sum.Tax, ServiceCharge: sum.ServiceCharge, TotalSales: sum.TotalSales,
			AverageOrder: sum.AverageOrder, GrossProfit: sum.GrossProfit, ReceivablesOutstanding: rec.Totals.Outstanding,
			Payments: make([]api.PaymentTotal, 0, len(pay.Methods)),
		}
		for _, m := range pay.Methods {
			row.Payments = append(row.Payments, api.PaymentTotal{MethodCode: m.MethodCode, Name: m.Name, Amount: m.Amount, Net: m.Net})
			t, ok := merged[m.MethodCode]
			if !ok {
				t = &api.PaymentTotal{MethodCode: m.MethodCode, Name: m.Name}
				merged[m.MethodCode] = t
				order = append(order, m.MethodCode)
			}
			t.Amount += m.Amount
			t.Net += m.Net
		}
		// A retired outlet with nothing in the range would only be a row of zeros.
		if o.Archived && row.OrderCount == 0 && row.Refunds == 0 && row.ReceivablesOutstanding == 0 {
			continue
		}
		out.Outlets = append(out.Outlets, row)
		t := &out.Totals
		t.OrderCount += row.OrderCount
		t.GrossSales += row.GrossSales
		t.Discounts += row.Discounts
		t.Refunds += row.Refunds
		t.NetSales += row.NetSales
		t.Tax += row.Tax
		t.ServiceCharge += row.ServiceCharge
		t.TotalSales += row.TotalSales
		t.ReceivablesOutstanding += row.ReceivablesOutstanding
		if row.GrossProfit != nil {
			if profit == nil {
				profit = new(int64)
			}
			*profit += *row.GrossProfit
		}
	}
	t := &out.Totals
	t.OutletName, t.GrossProfit = "Semua outlet", profit
	if t.OrderCount > 0 {
		t.AverageOrder = (t.NetSales + t.OrderCount/2) / t.OrderCount
	}
	t.Payments = make([]api.PaymentTotal, 0, len(order))
	for _, c := range order {
		t.Payments = append(t.Payments, *merged[c])
	}
	return out, nil
}

// ownerByOutlet is the day per outlet for the owner summary: only when more than one outlet is asked.
func ownerByOutlet(ctx context.Context, q *store.Queries, businessID uuid.UUID, w window, outlets []uuid.UUID) ([]api.OwnerOutletDay, error) {
	if outlets != nil && len(outlets) < 2 {
		return nil, nil
	}
	list, err := q.ReportOutlets(ctx, store.ReportOutletsParams{BusinessID: businessID, OutletIds: outlets})
	if err != nil {
		return nil, fmt.Errorf("report outlets: %w", err)
	}
	var active []store.ReportOutletsRow
	for _, o := range list {
		if !o.Archived {
			active = append(active, o)
		}
	}
	if len(active) < 2 {
		return nil, nil
	}
	out := make([]api.OwnerOutletDay, 0, len(active))
	for _, o := range active {
		r, err := q.SalesTotals(ctx, store.SalesTotalsParams{BusinessID: businessID, FromTs: &w.from, ToTs: &w.to, OutletIds: []uuid.UUID{o.ID}})
		if err != nil {
			return nil, fmt.Errorf("sales totals of %s: %w", o.ID, err)
		}
		out = append(out, api.OwnerOutletDay{OutletID: o.ID, OutletName: o.Name, NetSales: r.GrossSales - r.Discounts - r.Refunds - r.TaxInsidePrice, OrderCount: r.OrderCount})
	}
	return out, nil
}
