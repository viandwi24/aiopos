package http

import (
	"net/http"

	"github.com/google/uuid"

	reports "pos/api/internal/core/reports/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// Extra reports (PAR-08): sales by category, refunds and voids, visitors. Same permission, range and
// outlet scope as the other standard reports.

func (a apiWithReports) extraReports(w http.ResponseWriter, r *http.Request) (reports.ExtraReports, bool) {
	c, ok := a.svc.(reports.ExtraReports)
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
	}
	return c, ok
}

func (a apiWithReports) GetReportsSalesByCategory(w http.ResponseWriter, r *http.Request, p gen.GetReportsSalesByCategoryParams) {
	svc, ok := a.extraReports(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laporan per kategori")
	if !ok {
		return
	}
	rep, err := svc.SalesByCategory(r.Context(), pr.BusinessID, salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.CategorySalesReport{Categories: make([]gen.ProductSalesRow, 0, len(rep.Categories)), Totals: toGenProductRow(rep.Totals, false)}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	for _, c := range rep.Categories {
		out.Categories = append(out.Categories, toGenProductRow(c, false))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsSalesByCategoryExport(w http.ResponseWriter, r *http.Request, p gen.GetReportsSalesByCategoryExportParams) {
	svc, ok := a.extraReports(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Ekspor laporan per kategori")
	if !ok {
		return
	}
	f, err := svc.ExportSalesByCategory(r.Context(), pr.BusinessID, string(deref(p.Format)), salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}

func (a apiWithReports) GetReportsRefundsVoids(w http.ResponseWriter, r *http.Request, p gen.GetReportsRefundsVoidsParams) {
	svc, ok := a.extraReports(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laporan refund dan batal")
	if !ok {
		return
	}
	rep, err := svc.VoidsRefunds(r.Context(), pr.BusinessID, salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.VoidRefundReport{
		Entries:  make([]gen.VoidRefundEntry, 0, len(rep.Entries)),
		ByReason: make([]gen.VoidRefundReason, 0, len(rep.ByReason)),
		ByActor:  make([]gen.VoidRefundActor, 0, len(rep.ByActor)),
		Totals: gen.VoidRefundTotals{
			RefundCount: int(rep.Totals.RefundCount), RefundAmount: rep.Totals.RefundAmount, RefundItemsValue: rep.Totals.RefundItemsValue,
			VoidOrderCount: int(rep.Totals.VoidOrderCount), VoidLineCount: int(rep.Totals.VoidLineCount), VoidAmount: rep.Totals.VoidAmount,
		},
	}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	for _, e := range rep.Entries {
		items := make([]gen.VoidRefundItem, 0, len(e.Items))
		for _, it := range e.Items {
			items = append(items, gen.VoidRefundItem{ProductName: it.ProductName, VariantName: it.VariantName, Qty: it.Qty, Amount: it.Amount})
		}
		out.Entries = append(out.Entries, gen.VoidRefundEntry{
			Kind: gen.VoidRefundEntryKind(e.Kind), Id: e.ID, OrderId: e.OrderID, OrderNumber: e.OrderNumber, OccurredAt: e.OccurredAt.UTC(),
			OutletId: e.OutletID, OutletName: e.OutletName, Amount: e.Amount, ItemsValue: e.ItemsValue, ReasonCode: e.ReasonCode,
			ReasonNote: e.ReasonNote, ActorId: e.ActorID, ActorName: e.ActorName, ApproverId: e.ApproverID, ApproverName: e.ApproverName,
			Items: items,
		})
	}
	for _, x := range rep.ByReason {
		out.ByReason = append(out.ByReason, gen.VoidRefundReason{Kind: gen.VoidRefundReasonKind(x.Kind), ReasonCode: x.ReasonCode, Count: int(x.Count), Amount: x.Amount})
	}
	for _, x := range rep.ByActor {
		out.ByActor = append(out.ByActor, gen.VoidRefundActor{
			MemberId: memberRef(x.MemberID), Name: x.Name, RefundCount: int(x.RefundCount), RefundAmount: x.RefundAmount,
			VoidOrderCount: int(x.VoidOrderCount), VoidLineCount: int(x.VoidLineCount), VoidAmount: x.VoidAmount,
		})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsRefundsVoidsExport(w http.ResponseWriter, r *http.Request, p gen.GetReportsRefundsVoidsExportParams) {
	svc, ok := a.extraReports(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Ekspor laporan refund dan batal")
	if !ok {
		return
	}
	f, err := svc.ExportVoidsRefunds(r.Context(), pr.BusinessID, string(deref(p.Format)), salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}

func (a apiWithReports) GetReportsVisitors(w http.ResponseWriter, r *http.Request, p gen.GetReportsVisitorsParams) {
	svc, ok := a.extraReports(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laporan pengunjung")
	if !ok {
		return
	}
	rep, err := svc.Visitors(r.Context(), pr.BusinessID, reports.VisitorQuery{
		SalesQuery: salesQuery(pr, p.From, p.To, outlets), Group: string(deref(p.Group)),
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	conv := func(v reports.VisitorRow) gen.VisitorRow {
		return gen.VisitorRow{Key: v.Key, OrderCount: int(v.OrderCount), TotalSales: v.TotalSales, AverageOrder: v.AverageOrder}
	}
	out := gen.VisitorReport{Group: gen.VisitorReportGroup(rep.Group), Rows: make([]gen.VisitorRow, 0, len(rep.Rows)), Totals: conv(rep.Totals), Peak: rep.Peak}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	for _, v := range rep.Rows {
		out.Rows = append(out.Rows, conv(v))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsVisitorsExport(w http.ResponseWriter, r *http.Request, p gen.GetReportsVisitorsExportParams) {
	svc, ok := a.extraReports(w, r)
	if !ok {
		return
	}
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Ekspor laporan pengunjung")
	if !ok {
		return
	}
	f, err := svc.ExportVisitors(r.Context(), pr.BusinessID, string(deref(p.Format)), reports.VisitorQuery{
		SalesQuery: salesQuery(pr, p.From, p.To, outlets), Group: string(deref(p.Group)),
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}

// memberRef is a member id for JSON: nil for the zero id (an entry whose actor is unknown).
func memberRef(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// tableRenderer is the reports service as the file writer of the loyalty reports; nil when it is not one.
func tableRenderer(svc reports.Service) reports.TableRenderer {
	t, _ := svc.(reports.TableRenderer)
	return t
}
