package http

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	reports "pos/api/internal/core/reports/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// Tax and fee reports (PAR-16). Same permission, range and outlet scope as the other standard reports.

func (a apiWithReports) chargeReports(w http.ResponseWriter, r *http.Request) (reports.ChargeReports, bool) {
	c, ok := a.svc.(reports.ChargeReports)
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
	}
	return c, ok
}

func toGenCharge(c reports.ChargeRow) gen.ChargeRow {
	return gen.ChargeRow{Name: c.Name, RateBp: c.RateBP, OrderCount: c.OrderCount, Base: c.Base, Amount: c.Amount, Refunded: c.Refunded, Net: c.Net}
}

func (a apiWithReports) chargeJSON(w http.ResponseWriter, r *http.Request, kind string, from, to openapi_types.Date, outlet *openapi_types.UUID) {
	svc, ok := a.chargeReports(w, r)
	if !ok {
		return
	}
	what := "Laporan pajak"
	if kind == "fees" {
		what = "Laporan biaya tambahan"
	}
	pr, outlets, ok := reportCaller(w, r, outlet, what)
	if !ok {
		return
	}
	sq := salesQuery(pr, from, to, outlets)
	var rep reports.ChargeReport
	var err error
	if kind == "fees" {
		rep, err = svc.Fees(r.Context(), pr.BusinessID, sq)
	} else {
		rep, err = svc.Taxes(r.Context(), pr.BusinessID, sq)
	}
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.ChargeReport{Rows: make([]gen.ChargeRow, 0, len(rep.Rows)), Totals: toGenCharge(rep.Totals)}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	for _, row := range rep.Rows {
		out.Rows = append(out.Rows, toGenCharge(row))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) chargeExport(w http.ResponseWriter, r *http.Request, kind string, from, to openapi_types.Date, outlet *openapi_types.UUID, format string) {
	svc, ok := a.chargeReports(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, outlet, "Ekspor laporan pajak dan biaya")
	if !ok {
		return
	}
	f, err := svc.ExportCharges(r.Context(), pr.BusinessID, kind, format, salesQuery(pr, from, to, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}

func (a apiWithReports) GetReportsTaxes(w http.ResponseWriter, r *http.Request, p gen.GetReportsTaxesParams) {
	a.chargeJSON(w, r, "taxes", p.From, p.To, p.OutletId)
}

func (a apiWithReports) GetReportsTaxesExport(w http.ResponseWriter, r *http.Request, p gen.GetReportsTaxesExportParams) {
	a.chargeExport(w, r, "taxes", p.From, p.To, p.OutletId, string(deref(p.Format)))
}

func (a apiWithReports) GetReportsFees(w http.ResponseWriter, r *http.Request, p gen.GetReportsFeesParams) {
	a.chargeJSON(w, r, "fees", p.From, p.To, p.OutletId)
}

func (a apiWithReports) GetReportsFeesExport(w http.ResponseWriter, r *http.Request, p gen.GetReportsFeesExportParams) {
	a.chargeExport(w, r, "fees", p.From, p.To, p.OutletId, string(deref(p.Format)))
}
