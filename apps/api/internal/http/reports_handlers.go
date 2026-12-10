package http

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	reports "pos/api/internal/core/reports/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// reportsHandlers serves the report reads (issue #150).
type reportsHandlers struct {
	svc reports.Service
}

// apiWithReports puts the report handlers over the rest of the API (see apiWithAuth).
type apiWithReports struct {
	gen.ServerInterface
	*reportsHandlers
}

func (a apiWithReports) GetReportsSalesSummary(w http.ResponseWriter, r *http.Request, p gen.GetReportsSalesSummaryParams) {
	a.salesSummary(w, r, p)
}

// reportCaller checks report.view and resolves the outlets the figures add up: the one asked for
// (403 outlet_out_of_scope when out of scope), else every outlet of the caller's scope (#143).
func reportCaller(w http.ResponseWriter, r *http.Request, outlet *openapi_types.UUID, what string) (auth.Principal, []uuid.UUID, bool) {
	pr, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return pr, nil, false
	}
	if !pr.Perms.Has(auth.ReportView) {
		httpx.WriteProblem(w, r, apperr.ErrForbidden.WithDetail("%s butuh izin report.view.", what))
		return pr, nil, false
	}
	var asked *uuid.UUID
	if outlet != nil {
		id := uuid.UUID(*outlet)
		asked = &id
	}
	outlets, err := pr.Scope.Filter(asked)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return pr, nil, false
	}
	return pr, outlets, true
}

func salesQuery(pr auth.Principal, from, to openapi_types.Date, outlets []uuid.UUID) reports.SalesQuery {
	return reports.SalesQuery{
		From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Outlets: outlets,
		ShowProfit: pr.Perms.Has(auth.ReportViewProfit), ShowExpected: pr.Perms.Has(auth.ShiftViewExpected),
	}
}

func header(h reports.Header) (from, to openapi_types.Date, tz string, devs []string) {
	from, _ = parseDate(h.From)
	to, _ = parseDate(h.To)
	devs = h.DevicesNotSynced
	if devs == nil {
		devs = []string{}
	}
	return from, to, h.Timezone, devs
}

func (h *reportsHandlers) salesSummary(w http.ResponseWriter, r *http.Request, p gen.GetReportsSalesSummaryParams) {
	// The route lets a supervisor in for report.view_own_shift; a summary of one shift does not
	// exist yet, so only report.view reads the figures of the whole business.
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Ringkasan penjualan")
	if !ok {
		return
	}
	sq := salesQuery(pr, p.From, p.To, outlets)
	if p.Basis != nil {
		sq.Basis = string(*p.Basis)
	}
	s, err := h.svc.SalesSummary(r.Context(), pr.BusinessID, sq)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	from, _ := parseDate(s.From)
	to, _ := parseDate(s.To)
	lwc := int(s.LinesWithoutCost)
	out := gen.SalesSummary{
		From: &from, To: &to, Timezone: &s.Timezone,
		GrossSales: moneyPtr(s.GrossSales), Discounts: moneyPtr(s.Discounts), Refunds: moneyPtr(s.Refunds),
		NetSales: moneyPtr(s.NetSales), Tax: moneyPtr(s.Tax), ServiceCharge: moneyPtr(s.ServiceCharge),
		TotalSales: moneyPtr(s.TotalSales), AverageOrder: moneyPtr(s.AverageOrder),
		OrderCount: countPtr(s.OrderCount), PaymentCount: countPtr(s.PaymentCount),
		GrossProfit: s.GrossProfit, LinesWithoutCost: &lwc,
		DevicesNotSynced: &s.DevicesNotSynced,
	}
	basis := gen.SalesSummaryBasis(s.Basis)
	out.Basis = &basis
	out.KasbonSold, out.KasbonCollected = moneyPtr(s.KasbonSold), moneyPtr(s.KasbonCollected)
	if s.GrossProfitHidden != "" {
		reason := gen.SalesSummaryGrossProfitHiddenReason(s.GrossProfitHidden)
		out.GrossProfitHiddenReason = &reason
	}
	series := make([]gen.SalesDay, 0, len(s.Series))
	for _, d := range s.Series {
		day, err := parseDate(d.Date)
		if err != nil {
			httpx.WriteProblem(w, r, fmt.Errorf("series day %q: %w", d.Date, err))
			return
		}
		series = append(series, gen.SalesDay{Date: day, NetSales: d.NetSales, Orders: int(d.OrderCount)})
	}
	out.Series = &series
	noStore(w) // a figure of today must not come from a cache
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsSalesByProduct(w http.ResponseWriter, r *http.Request, p gen.GetReportsSalesByProductParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laporan per produk")
	if !ok {
		return
	}
	rep, err := a.svc.SalesByProduct(r.Context(), pr.BusinessID, salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.ProductSalesReport{Variants: make([]gen.ProductSalesRow, 0, len(rep.Variants)),
		Categories: make([]gen.ProductSalesRow, 0, len(rep.Categories)), Totals: toGenProductRow(rep.Totals, false)}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	for _, v := range rep.Variants {
		out.Variants = append(out.Variants, toGenProductRow(v, true))
	}
	for _, c := range rep.Categories {
		out.Categories = append(out.Categories, toGenProductRow(c, false))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func toGenProductRow(p reports.ProductRow, variant bool) gen.ProductSalesRow {
	out := gen.ProductSalesRow{
		CategoryId: p.CategoryID, CategoryName: &p.CategoryName, Qty: p.Qty, RefundedQty: p.RefundedQty,
		GrossSales: p.GrossSales, Discounts: p.Discounts, Refunds: p.Refunds, TaxInsidePrice: p.TaxInsidePrice,
		NetSales: p.NetSales, GrossProfit: p.GrossProfit, LinesWithoutCost: int(p.LinesWithoutCost),
	}
	if variant {
		out.VariantId, out.ProductId = &p.VariantID, &p.ProductID
		out.ProductName, out.VariantName, out.Sku = &p.ProductName, &p.VariantName, &p.SKU
	}
	return out
}

func (a apiWithReports) GetReportsPaymentMethods(w http.ResponseWriter, r *http.Request, p gen.GetReportsPaymentMethodsParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laporan metode bayar")
	if !ok {
		return
	}
	rep, err := a.svc.PaymentMethods(r.Context(), pr.BusinessID, salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	conv := func(m reports.MethodRow) gen.PaymentMethodRow {
		return gen.PaymentMethodRow{
			MethodCode: m.MethodCode, Name: m.Name, Kind: m.Kind, PaymentCount: int(m.PaymentCount), Amount: m.Amount,
			RefundCount: int(m.RefundCount), Refunded: m.Refunded, Net: m.Net, CollectedCount: int(m.CollectedCount), Collected: m.Collected,
		}
	}
	out := gen.PaymentMethodReport{Methods: make([]gen.PaymentMethodRow, 0, len(rep.Methods)), Totals: conv(rep.Totals)}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	for _, m := range rep.Methods {
		out.Methods = append(out.Methods, conv(m))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsShiftsCashiers(w http.ResponseWriter, r *http.Request, p gen.GetReportsShiftsCashiersParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laporan shift dan kasir")
	if !ok {
		return
	}
	rep, err := a.svc.ShiftsCashiers(r.Context(), pr.BusinessID, salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	conv := func(c reports.CashierRow) gen.CashierReportRow {
		return gen.CashierReportRow{
			MemberId: c.MemberID, Name: c.Name, OrderCount: int(c.OrderCount), TotalSales: c.TotalSales,
			VoidCount: int(c.VoidCount), VoidedLines: int(c.VoidedLines), VoidAmount: c.VoidAmount,
			RefundCount: int(c.RefundCount), RefundAmount: c.RefundAmount,
		}
	}
	out := gen.ShiftCashierReport{Shifts: make([]gen.ShiftReportRow, 0, len(rep.Shifts)),
		Cashiers: make([]gen.CashierReportRow, 0, len(rep.Cashiers)), Totals: conv(rep.Totals)}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	for _, s := range rep.Shifts {
		out.Shifts = append(out.Shifts, gen.ShiftReportRow{
			ShiftId: s.ShiftID, OutletId: s.OutletID, OutletName: s.OutletName, DeviceCode: s.DeviceCode,
			Status: gen.ShiftReportRowStatus(s.Status), OpenedByName: s.OpenedByName, ClosedByName: s.ClosedByName,
			OpenedAt: s.OpenedAt, ClosedAt: s.ClosedAt, OpeningCash: s.OpeningCash, ExpectedCash: s.ExpectedCash,
			CountedCash: s.CountedCash, Variance: s.Variance, OrderCount: int(s.OrderCount), SalesTotal: s.SalesTotal,
		})
	}
	for _, c := range rep.Cashiers {
		out.Cashiers = append(out.Cashiers, conv(c))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsReceivables(w http.ResponseWriter, r *http.Request, p gen.GetReportsReceivablesParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laporan kasbon")
	if !ok {
		return
	}
	rep, err := a.svc.Receivables(r.Context(), pr.BusinessID, salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	conv := func(c reports.ReceivableRow) gen.ReceivableReportRow {
		row := gen.ReceivableReportRow{
			CustomerId: c.CustomerID, Name: c.Name, ReceivableCount: int(c.ReceivableCount), Total: c.Total, Paid: c.Paid,
			WrittenOff: c.WrittenOff, Outstanding: c.Outstanding, Overdue: c.Overdue, DaysOverdue: int(c.DaysOverdue),
		}
		if c.NextDueDate != nil {
			if d, err := parseDate(*c.NextDueDate); err == nil {
				row.NextDueDate = &d
			}
		}
		return row
	}
	out := gen.ReceivableReport{Customers: make([]gen.ReceivableReportRow, 0, len(rep.Customers)), Totals: conv(rep.Totals)}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	out.AsOf, _ = parseDate(rep.AsOf)
	for _, c := range rep.Customers {
		out.Customers = append(out.Customers, conv(c))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsOwnerSummary(w http.ResponseWriter, r *http.Request, p gen.GetReportsOwnerSummaryParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Ringkasan pemilik")
	if !ok {
		return
	}
	q := reports.OwnerQuery{Outlets: outlets, ShowProfit: pr.Perms.Has(auth.ReportViewProfit), ShowExpected: pr.Perms.Has(auth.ShiftViewExpected)}
	if p.Date != nil {
		q.Date = p.Date.Format("2006-01-02")
	}
	if p.Basis != nil {
		q.Basis = string(*p.Basis)
	}
	s, err := a.svc.OwnerSummary(r.Context(), pr.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	day := func(f reports.DayFigures) gen.OwnerDayFigures {
		d, _ := parseDate(f.Date)
		return gen.OwnerDayFigures{Date: d, NetSales: f.NetSales, OrderCount: int(f.OrderCount), AverageOrder: f.AverageOrder, GrossProfit: f.GrossProfit}
	}
	out := gen.OwnerSummary{
		Timezone: s.Timezone, Today: day(s.Today), LastWeek: day(s.LastWeek),
		TopProducts:      make([]gen.OwnerTopProduct, 0, len(s.TopProducts)),
		LowStock:         make([]gen.OwnerLowStock, 0, len(s.LowStock)),
		ReceivablesDue:   gen.OwnerReceivablesDue{Count: int(s.ReceivablesDueCount), Amount: s.ReceivablesDue},
		Devices:          make([]gen.OwnerDevice, 0, len(s.Devices)),
		DevicesNotSynced: s.DevicesNotSynced,
		ByOutlet:         make([]gen.OwnerOutletDay, 0, len(s.ByOutlet)),
	}
	for _, o := range s.ByOutlet {
		out.ByOutlet = append(out.ByOutlet, gen.OwnerOutletDay{OutletId: o.OutletID, OutletName: o.OutletName, NetSales: o.NetSales, OrderCount: int(o.OrderCount)})
	}
	if out.DevicesNotSynced == nil {
		out.DevicesNotSynced = []string{}
	}
	out.Date, _ = parseDate(s.Date)
	ob := gen.OwnerSummaryBasis(s.Basis)
	out.Basis = &ob
	for _, t := range s.TopProducts {
		out.TopProducts = append(out.TopProducts, gen.OwnerTopProduct{VariantId: t.VariantID, ProductName: t.ProductName, VariantName: t.VariantName, Qty: t.Qty, NetSales: t.NetSales})
	}
	for _, l := range s.LowStock {
		out.LowStock = append(out.LowStock, gen.OwnerLowStock{VariantId: l.VariantID, OutletName: l.OutletName, ProductName: l.ProductName,
			VariantName: l.VariantName, OnHand: l.OnHand, MinStock: l.MinStock})
	}
	if l := s.LastClosedShift; l != nil {
		out.LastClosedShift = &gen.OwnerLastShift{ShiftId: l.ShiftID, OutletName: l.OutletName, DeviceCode: l.DeviceCode, ClosedAt: l.ClosedAt, Variance: l.Variance}
	}
	for _, d := range s.Devices {
		out.Devices = append(out.Devices, gen.OwnerDevice{Code: d.Code, Name: d.Name, LastSyncAt: d.LastSyncAt, Stale: d.Stale})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsReportExport(w http.ResponseWriter, r *http.Request, report gen.GetReportsReportExportParamsReport, p gen.GetReportsReportExportParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Ekspor laporan")
	if !ok {
		return
	}
	f, err := a.svc.Export(r.Context(), pr.BusinessID, string(report), string(deref(p.Format)), salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.FileName+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.Data)
}

func moneyPtr(v int64) *gen.Money { m := gen.Money(v); return &m }
func countPtr(v int64) *int       { n := int(v); return &n }

func toGenComparisonRow(r reports.OutletComparisonRow) gen.OutletComparisonRow {
	out := gen.OutletComparisonRow{
		OutletName: r.OutletName, OrderCount: int(r.OrderCount), GrossSales: r.GrossSales, Discounts: r.Discounts, Refunds: r.Refunds,
		NetSales: r.NetSales, Tax: r.Tax, ServiceCharge: r.ServiceCharge, TotalSales: r.TotalSales, AverageOrder: r.AverageOrder,
		GrossProfit: r.GrossProfit, ReceivablesOutstanding: r.ReceivablesOutstanding,
		Payments: make([]struct {
			Amount     gen.Money       `json:"amount"`
			MethodCode string          `json:"method_code"`
			Name       string          `json:"name"`
			Net        gen.SignedMoney `json:"net"`
		}, 0, len(r.Payments)),
	}
	if r.OutletID != nil {
		id := openapi_types.UUID(*r.OutletID)
		out.OutletId = &id
	}
	for _, p := range r.Payments {
		out.Payments = append(out.Payments, struct {
			Amount     gen.Money       `json:"amount"`
			MethodCode string          `json:"method_code"`
			Name       string          `json:"name"`
			Net        gen.SignedMoney `json:"net"`
		}{Amount: p.Amount, MethodCode: p.MethodCode, Name: p.Name, Net: p.Net})
	}
	return out
}

func (a apiWithReports) GetReportsOutletComparison(w http.ResponseWriter, r *http.Request, p gen.GetReportsOutletComparisonParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Perbandingan outlet")
	if !ok {
		return
	}
	c, err := a.svc.OutletComparison(r.Context(), pr.BusinessID, salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	from, to, tz, devs := header(c.Header)
	out := gen.OutletComparison{From: from, To: to, Timezone: tz, DevicesNotSynced: &devs, Outlets: make([]gen.OutletComparisonRow, 0, len(c.Outlets)), Totals: toGenComparisonRow(c.Totals)}
	for _, o := range c.Outlets {
		out.Outlets = append(out.Outlets, toGenComparisonRow(o))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}
