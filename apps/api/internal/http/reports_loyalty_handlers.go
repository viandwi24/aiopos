package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	reports "pos/api/internal/core/reports/api"
	"pos/api/internal/http/gen"
	loyalty "pos/api/internal/modules/loyalty/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// Loyalty reports (PAR-08): points and promo use. They read through the module's api, so the module
// being off is the module's own 409 module_not_active. Same permission (report.view) and range as the
// other reports; exports are written by the reports service's renderer so they look alike.

func (h *loyaltyHandlers) reporter(w http.ResponseWriter, r *http.Request) (loyalty.Reports, bool) {
	c, ok := h.svc.(loyalty.Reports)
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
	}
	return c, ok
}

func (h *loyaltyHandlers) renderer(w http.ResponseWriter, r *http.Request) (reports.TableRenderer, bool) {
	if h.render == nil {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
		return nil, false
	}
	return h.render, true
}

// pointsCaller is reportCaller for the points report: points belong to the whole business, not to an
// outlet, so only a caller who sees every outlet may read them.
func pointsCaller(w http.ResponseWriter, r *http.Request, what string) (auth.Principal, bool) {
	pr, outlets, ok := reportCaller(w, r, nil, what)
	if !ok {
		return pr, false
	}
	if outlets != nil {
		httpx.WriteProblem(w, r, apperr.ErrForbidden.WithDetail("%s mencakup seluruh usaha dan butuh akses ke semua outlet.", what))
		return pr, false
	}
	return pr, true
}

func loyaltyQuery(from, to openapi_types.Date, outlets []uuid.UUID) loyalty.ReportQuery {
	return loyalty.ReportQuery{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Outlets: outlets}
}

func pointsView(rep loyalty.PointsReport) gen.LoyaltyPointsReport {
	from, _ := parseDate(rep.From)
	to, _ := parseDate(rep.To)
	out := gen.LoyaltyPointsReport{
		From: from, To: to, Timezone: rep.Timezone, Earned: rep.Earned, Redeemed: rep.Redeemed, Reversed: rep.Reversed,
		Restored: rep.Restored, Adjusted: rep.Adjusted, Net: rep.Net, OutstandingPoints: rep.OutstandingPoints,
		OutstandingMembers: rep.OutstandingMembers, OutstandingValue: rep.OutstandingValue,
		Members: make([]gen.LoyaltyPointsMember, 0, len(rep.Members)),
	}
	for _, m := range rep.Members {
		out.Members = append(out.Members, gen.LoyaltyPointsMember{
			CustomerId: m.CustomerID, Name: m.Name, Phone: m.Phone, Earned: m.Earned, Redeemed: m.Redeemed, Reversed: m.Reversed,
			Restored: m.Restored, Adjusted: m.Adjusted, Net: m.Net, Balance: m.Balance,
		})
	}
	return out
}

func promoUsageView(rep loyalty.PromoUsageReport) gen.PromoUsageReport {
	from, _ := parseDate(rep.From)
	to, _ := parseDate(rep.To)
	conv := func(p loyalty.PromoUsageRow) gen.PromoUsageRow {
		return gen.PromoUsageRow{PromoId: p.PromoID, Name: p.Name, Archived: p.Archived, OrderCount: p.OrderCount, Discount: p.Discount, Sales: p.Sales}
	}
	out := gen.PromoUsageReport{From: from, To: to, Timezone: rep.Timezone, Promos: make([]gen.PromoUsageRow, 0, len(rep.Promos)), Totals: conv(rep.Totals)}
	for _, p := range rep.Promos {
		out.Promos = append(out.Promos, conv(p))
	}
	return out
}

func (a apiWithLoyalty) GetReportsLoyaltyPoints(w http.ResponseWriter, r *http.Request, p gen.GetReportsLoyaltyPointsParams) {
	svc, ok := a.reporter(w, r)
	if !ok {
		return
	}
	pr, ok := pointsCaller(w, r, "Laporan poin")
	if !ok {
		return
	}
	rep, err := svc.PointsReport(r.Context(), pr.BusinessID, loyaltyQuery(p.From, p.To, nil))
	a.reply(w, r, http.StatusOK, pointsView(rep), err)
}

func (a apiWithLoyalty) GetReportsLoyaltyPointsExport(w http.ResponseWriter, r *http.Request, p gen.GetReportsLoyaltyPointsExportParams) {
	svc, ok := a.reporter(w, r)
	if !ok {
		return
	}
	render, ok := a.renderer(w, r)
	if !ok {
		return
	}
	pr, ok := pointsCaller(w, r, "Ekspor laporan poin")
	if !ok {
		return
	}
	q := loyaltyQuery(p.From, p.To, nil)
	rep, err := svc.PointsReport(r.Context(), pr.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	f, err := render.Render(string(deref(p.Format)), "laporan-loyalty-points-"+q.From+"-"+q.To, pointsTables(rep))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}

func pointsTables(rep loyalty.PointsReport) []reports.Table {
	sum := reports.Table{Title: "Ringkasan", Headers: []string{"Keterangan", "Nilai"}, Rows: [][]any{
		{"Dari", rep.From}, {"Sampai", rep.To}, {"Zona waktu", rep.Timezone},
		{"Poin didapat", rep.Earned}, {"Poin dipakai", rep.Redeemed}, {"Poin ditarik (refund)", rep.Reversed},
		{"Poin dikembalikan", rep.Restored}, {"Penyesuaian", rep.Adjusted}, {"Perubahan bersih", rep.Net},
		{"Poin beredar", rep.OutstandingPoints}, {"Pelanggan dengan poin", rep.OutstandingMembers}, {"Nilai poin beredar", rep.OutstandingValue},
	}}
	m := reports.Table{Title: "Per pelanggan", Headers: []string{"Pelanggan", "Telepon", "Didapat", "Dipakai", "Ditarik", "Dikembalikan", "Penyesuaian", "Bersih", "Saldo"}}
	for _, x := range rep.Members {
		phone := ""
		if x.Phone != nil {
			phone = *x.Phone
		}
		m.Rows = append(m.Rows, []any{x.Name, phone, x.Earned, x.Redeemed, x.Reversed, x.Restored, x.Adjusted, x.Net, x.Balance})
	}
	return []reports.Table{sum, m}
}

func (a apiWithLoyalty) GetReportsPromoUsage(w http.ResponseWriter, r *http.Request, p gen.GetReportsPromoUsageParams) {
	svc, ok := a.reporter(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laporan pemakaian promo")
	if !ok {
		return
	}
	rep, err := svc.PromoUsage(r.Context(), pr.BusinessID, loyaltyQuery(p.From, p.To, outlets))
	a.reply(w, r, http.StatusOK, promoUsageView(rep), err)
}

func (a apiWithLoyalty) GetReportsPromoUsageExport(w http.ResponseWriter, r *http.Request, p gen.GetReportsPromoUsageExportParams) {
	svc, ok := a.reporter(w, r)
	if !ok {
		return
	}
	render, ok := a.renderer(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Ekspor laporan pemakaian promo")
	if !ok {
		return
	}
	q := loyaltyQuery(p.From, p.To, outlets)
	rep, err := svc.PromoUsage(r.Context(), pr.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	t := reports.Table{Title: "Pemakaian promo", Headers: []string{"Promo", "Diarsipkan", "Jumlah pesanan", "Diskon", "Nilai pesanan"}}
	for _, x := range rep.Promos {
		archived := "Tidak"
		if x.Archived {
			archived = "Ya"
		}
		t.Rows = append(t.Rows, []any{x.Name, archived, x.OrderCount, x.Discount, x.Sales})
	}
	t.Rows = append(t.Rows, []any{"Total (tiap pesanan sekali)", "", rep.Totals.OrderCount, rep.Totals.Discount, rep.Totals.Sales})
	f, err := render.Render(string(deref(p.Format)), "laporan-promo-usage-"+q.From+"-"+q.To, []reports.Table{t})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}
