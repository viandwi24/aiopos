package http

import (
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

// Simple finance (PAR-03, docs/specs/finance.md): the handlers ride on apiWithReports. Reads check
// report.view through reportCaller (and narrow outlets by the caller's scope); writes check
// finance.manage here as well as in the route policy.

func financeWriter(w http.ResponseWriter, r *http.Request) (auth.Principal, reports.Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return p, reports.Actor{}, false
	}
	if !p.Perms.Has(auth.FinanceManage) {
		httpx.WriteProblem(w, r, apperr.ErrForbidden.WithDetail("Mencatat keuangan butuh izin finance.manage."))
		return p, reports.Actor{}, false
	}
	return p, reports.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		Scope:        p.Scope,
	}, true
}

func toGenFinanceCategory(c reports.Category) gen.FinanceCategory {
	return gen.FinanceCategory{Id: c.ID, Name: c.Name, Kind: gen.FinanceCategoryKind(c.Kind), Archived: c.Archived}
}

func toGenFinanceEntry(e reports.Entry) gen.FinanceEntry {
	day, _ := parseDate(e.OccurredOn)
	out := gen.FinanceEntry{
		Id: e.ID, Kind: gen.FinanceEntryKind(e.Kind), CategoryId: e.CategoryID, CategoryName: e.CategoryName,
		Amount: e.Amount, OccurredOn: day, Note: e.Note, CreatedAt: e.CreatedAt,
		OutletId: uuidToOpenapi(e.OutletID), OutletName: &e.OutletName,
		VoidsEntryId: uuidToOpenapi(e.VoidsEntryID), VoidedByEntryId: uuidToOpenapi(e.VoidedByEntryID),
	}
	if e.CreatedBy != nil {
		id, name := openapi_types.UUID(e.CreatedBy.ID), e.CreatedBy.Name
		out.CreatedBy, out.CreatedByName = &id, &name
	}
	return out
}

func uuidToOpenapi(p *uuid.UUID) *openapi_types.UUID {
	if p == nil {
		return nil
	}
	id := openapi_types.UUID(*p)
	return &id
}

func (a apiWithReports) GetFinanceCategories(w http.ResponseWriter, r *http.Request, p gen.GetFinanceCategoriesParams) {
	pr, _, ok := reportCaller(w, r, nil, "Kategori keuangan")
	if !ok {
		return
	}
	items, err := a.svc.Categories(r.Context(), pr.BusinessID, p.IncludeArchived != nil && *p.IncludeArchived)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := make([]gen.FinanceCategory, 0, len(items))
	for _, c := range items {
		out = append(out, toGenFinanceCategory(c))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": out})
}

func (a apiWithReports) PostFinanceCategories(w http.ResponseWriter, r *http.Request, _ gen.PostFinanceCategoriesParams) {
	pr, actor, ok := financeWriter(w, r)
	if !ok {
		return
	}
	var in gen.PostFinanceCategoriesJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := a.svc.CreateCategory(r.Context(), pr.BusinessID, actor, in.Id, in.Name, string(in.Kind))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, toGenFinanceCategory(c))
}

func entryQuery(from, to openapi_types.Date, outlets []uuid.UUID, kind *string, category *openapi_types.UUID) reports.EntryQuery {
	q := reports.EntryQuery{Range: reports.Range{From: from.Format("2006-01-02"), To: to.Format("2006-01-02")}, Outlets: outlets}
	if kind != nil {
		q.Kind = *kind
	}
	q.CategoryID = uuidPtr(category)
	return q
}

func (a apiWithReports) GetFinanceEntries(w http.ResponseWriter, r *http.Request, p gen.GetFinanceEntriesParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Catatan keuangan")
	if !ok {
		return
	}
	var kind *string
	if p.Kind != nil {
		k := string(*p.Kind)
		kind = &k
	}
	q := entryQuery(p.From, p.To, outlets, kind, p.CategoryId)
	if p.Limit != nil {
		q.Limit = *p.Limit
	}
	if p.Cursor != nil {
		q.Cursor = *p.Cursor
	}
	page, err := a.svc.Entries(r.Context(), pr.BusinessID, q)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.FinanceEntryPage{Items: make([]gen.FinanceEntry, 0, len(page.Items))}
	for _, e := range page.Items {
		out.Items = append(out.Items, toGenFinanceEntry(e))
	}
	if page.NextCursor != "" {
		out.NextCursor = &page.NextCursor
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) PostFinanceEntries(w http.ResponseWriter, r *http.Request, _ gen.PostFinanceEntriesParams) {
	pr, actor, ok := financeWriter(w, r)
	if !ok {
		return
	}
	var in gen.PostFinanceEntriesJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	input := reports.EntryInput{
		ID: in.Id, OutletID: uuidPtr(in.OutletId), CategoryID: in.CategoryId, Amount: int64(in.Amount),
		OccurredOn: in.OccurredOn.Format("2006-01-02"),
	}
	if in.Note != nil {
		input.Note = *in.Note
	}
	e, err := a.svc.RecordEntry(r.Context(), pr.BusinessID, actor, input)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, toGenFinanceEntry(e))
}

func (a apiWithReports) PostFinanceEntriesEntryIdVoid(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostFinanceEntriesEntryIdVoidParams) {
	pr, actor, ok := financeWriter(w, r)
	if !ok {
		return
	}
	var in gen.PostFinanceEntriesEntryIdVoidJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	e, err := a.svc.VoidEntry(r.Context(), pr.BusinessID, actor, id, reports.VoidInput{ID: in.Id, Reason: in.Reason})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, toGenFinanceEntry(e))
}

func (a apiWithReports) GetFinanceEntriesExport(w http.ResponseWriter, r *http.Request, p gen.GetFinanceEntriesExportParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Ekspor catatan keuangan")
	if !ok {
		return
	}
	var kind *string
	if p.Kind != nil {
		k := string(*p.Kind)
		kind = &k
	}
	f, err := a.svc.ExportEntries(r.Context(), pr.BusinessID, string(deref(p.Format)), entryQuery(p.From, p.To, outlets, kind, p.CategoryId))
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

func toGenCategoryTotals(in []reports.CategoryTotal) []gen.ProfitLossCategory {
	out := make([]gen.ProfitLossCategory, 0, len(in))
	for _, c := range in {
		out = append(out, gen.ProfitLossCategory{CategoryId: c.CategoryID, CategoryName: c.CategoryName, Net: c.Net, EntryCount: int(c.EntryCount)})
	}
	return out
}

func signed(p *int64) *gen.SignedMoney {
	if p == nil {
		return nil
	}
	m := gen.SignedMoney(*p)
	return &m
}

func (a apiWithReports) GetReportsProfitLoss(w http.ResponseWriter, r *http.Request, p gen.GetReportsProfitLossParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Laba Rugi")
	if !ok {
		return
	}
	rep, err := a.svc.ProfitLoss(r.Context(), pr.BusinessID, salesQuery(pr, p.From, p.To, outlets))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.ProfitLossReport{
		NetSales: rep.NetSales, Cogs: signed(rep.Cogs), GrossProfit: signed(rep.GrossProfit),
		SalesWithoutCost: signed(rep.SalesWithoutCost), LinesWithoutCost: int(rep.LinesWithoutCost),
		OtherExpenses: rep.OtherExpenses, OtherIncome: rep.OtherIncome, NetProfit: signed(rep.NetProfit),
		Expenses: toGenCategoryTotals(rep.Expenses), Income: toGenCategoryTotals(rep.Income),
	}
	out.From, out.To, out.Timezone, out.DevicesNotSynced = header(rep.Header)
	if rep.GrossProfitHidden != "" {
		reason := gen.ProfitLossReportGrossProfitHiddenReason(rep.GrossProfitHidden)
		out.GrossProfitHiddenReason = &reason
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithReports) GetReportsStockValue(w http.ResponseWriter, r *http.Request, p gen.GetReportsStockValueParams) {
	pr, outlets, ok := reportCaller(w, r, p.OutletId, "Nilai persediaan")
	if !ok {
		return
	}
	rep, err := a.svc.StockValue(r.Context(), pr.BusinessID, reports.SalesQuery{Outlets: outlets, ShowProfit: pr.Perms.Has(auth.ReportViewProfit)})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.StockValueReport{AsOf: rep.AsOf, Total: signed(rep.Total), VariantsWithoutCost: int(rep.VariantsWithoutCost),
		Rows: make([]gen.StockValueRow, 0, len(rep.Rows))}
	for _, x := range rep.Rows {
		var cost *gen.Money
		if x.Cost != nil {
			c := gen.Money(*x.Cost)
			cost = &c
		}
		out.Rows = append(out.Rows, gen.StockValueRow{
			OutletId: x.OutletID, OutletName: x.OutletName, VariantId: x.VariantID, ProductId: x.ProductID,
			ProductName: x.ProductName, VariantName: x.VariantName, Sku: x.SKU, OnHand: x.OnHand,
			HasCost: x.HasCost, Cost: cost, Value: signed(x.Value),
		})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}
