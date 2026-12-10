package http

import (
	"net/http"
	"time"

	reports "pos/api/internal/core/reports/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// Customer report (PAR-04): same permission, range and outlet scope as the other standard reports.

func (a apiWithReports) customerReports(w http.ResponseWriter, r *http.Request) (reports.CustomerReports, bool) {
	c, ok := a.svc.(reports.CustomerReports)
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
	}
	return c, ok
}

func (a apiWithReports) GetReportsCustomers(w http.ResponseWriter, r *http.Request, p gen.GetReportsCustomersParams) {
	svc, ok := a.customerReports(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laporan pelanggan")
	if !ok {
		return
	}
	rep, err := svc.Customers(r.Context(), pr.BusinessID, reports.CustomerQuery{
		SalesQuery: salesQuery(pr, p.From, p.To, outlets), Sort: string(deref(p.Sort)),
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	conv := func(c reports.CustomerRow) gen.CustomerReportRow {
		row := gen.CustomerReportRow{
			Name: c.Name, Phone: c.Phone, OrderCount: int(c.OrderCount), TotalSpent: c.TotalSpent, Refunds: c.Refunds,
			NetSpent: c.NetSpent, AverageOrder: c.AverageOrder, Outstanding: c.Outstanding,
		}
		if c.CustomerID != nil {
			row.CustomerId = c.CustomerID
		}
		if c.LastVisit != nil {
			t := c.LastVisit.UTC().Truncate(time.Second)
			row.LastVisitAt = &t
		}
		return row
	}
	out := gen.CustomerReport{Sort: gen.CustomerReportSort(rep.Sort), Customers: make([]gen.CustomerReportRow, 0, len(rep.Customers)), Totals: conv(rep.Totals)}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	for _, c := range rep.Customers {
		out.Customers = append(out.Customers, conv(c))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsCustomersExport(w http.ResponseWriter, r *http.Request, p gen.GetReportsCustomersExportParams) {
	svc, ok := a.customerReports(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Ekspor laporan pelanggan")
	if !ok {
		return
	}
	f, err := svc.ExportCustomers(r.Context(), pr.BusinessID, string(deref(p.Format)), reports.CustomerQuery{
		SalesQuery: salesQuery(pr, p.From, p.To, outlets), Sort: string(deref(p.Sort)),
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}
