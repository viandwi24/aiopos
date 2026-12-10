package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	purchasing "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// Advanced purchasing (PAR-13): returns to a supplier, credit notes, the cost method, supplier import and export,
// and the report. Who may call is the route policy's (purchasing.manage); the service applies the module switch and
// the outlet scope.

func purchasingNullUUID(id uuid.NullUUID) *openapi_types.UUID {
	if !id.Valid {
		return nil
	}
	v := openapi_types.UUID(id.UUID)
	return &v
}

func toGenReturn(r purchasing.Return, detail bool) gen.PurchasingReturn {
	out := gen.PurchasingReturn{
		Id: r.ID, Number: r.Number, Status: gen.PurchasingReturnStatus(r.Status), SupplierId: r.SupplierID, SupplierName: r.SupplierName,
		OutletId: r.OutletID, OutletName: r.OutletName, Note: optText(r.Note), Total: r.Total, LineCount: r.LineCount,
		CreatedAt: r.CreatedAt, SentAt: r.SentAt, CancelledAt: r.CancelledAt, CreditId: purchasingNullUUID(r.CreditID),
		CreditAmount: r.CreditAmount, CreditUsed: r.CreditUsed,
	}
	if r.Settlement != "" {
		s := gen.PurchasingReturnSettlement(r.Settlement)
		out.Settlement = &s
	}
	if detail {
		lines := make([]gen.PurchasingReturnLine, 0, len(r.Lines))
		for _, l := range r.Lines {
			lines = append(lines, gen.PurchasingReturnLine{Id: l.ID, VariantId: l.VariantID, Name: l.Name, Qty: l.Qty, UnitCost: l.UnitCost, LineTotal: l.LineTotal})
		}
		out.Lines = &lines
	}
	return out
}

func returnInput(id openapi_types.UUID, in gen.PurchasingReturnInput) purchasing.ReturnInput {
	out := purchasing.ReturnInput{ID: id, SupplierID: in.SupplierId, OutletID: in.OutletId, Note: stockStr(in.Note)}
	if in.Lines != nil {
		for _, l := range *in.Lines {
			li := purchasing.ReturnLineInput{VariantID: l.VariantId, Qty: l.Qty, UnitCost: l.UnitCost}
			if l.Id != nil {
				li.ID = uuid.UUID(*l.Id)
			}
			out.Lines = append(out.Lines, li)
		}
	}
	return out
}

func (a apiWithPurchasing) GetPurchasingSettings(w http.ResponseWriter, r *http.Request, _ gen.GetPurchasingSettingsParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	s, err := a.svc.Settings(r.Context(), p.BusinessID)
	purchasingWrite(w, r, http.StatusOK, gen.PurchasingSettings{CostMethod: gen.PurchasingSettingsCostMethod(s.CostMethod)}, err)
}

func (a apiWithPurchasing) PutPurchasingSettings(w http.ResponseWriter, r *http.Request, _ gen.PutPurchasingSettingsParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutPurchasingSettingsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.SetSettings(r.Context(), p.BusinessID, purchasing.Settings{CostMethod: string(in.CostMethod)}, purchasingActor(p))
	purchasingWrite(w, r, http.StatusOK, gen.PurchasingSettings{CostMethod: gen.PurchasingSettingsCostMethod(s.CostMethod)}, err)
}

func (a apiWithPurchasing) GetPurchasingReturns(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingReturnsParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	f := purchasing.ReturnFilter{Outlets: outlets, SupplierID: stockUUID(q.SupplierId), Limit: stockInt(q.Limit), Offset: stockInt(q.Offset)}
	if q.Status != nil {
		f.Status = string(*q.Status)
	}
	items, err := a.svc.Returns(r.Context(), p.BusinessID, f)
	out := make([]gen.PurchasingReturn, 0, len(items))
	for _, x := range items {
		out = append(out, toGenReturn(x, false))
	}
	purchasingWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a apiWithPurchasing) PostPurchasingReturns(w http.ResponseWriter, r *http.Request, _ gen.PostPurchasingReturnsParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostPurchasingReturnsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	x, err := a.svc.CreateReturn(r.Context(), p.BusinessID, returnInput(in.Id, in), outlets, purchasingActor(p))
	purchasingWrite(w, r, http.StatusCreated, toGenReturn(x, true), err)
}

func (a apiWithPurchasing) GetPurchasingReturnsReturnId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetPurchasingReturnsReturnIdParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	x, err := a.svc.Return(r.Context(), p.BusinessID, id, outlets)
	purchasingWrite(w, r, http.StatusOK, toGenReturn(x, true), err)
}

func (a apiWithPurchasing) PutPurchasingReturnsReturnId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutPurchasingReturnsReturnIdParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutPurchasingReturnsReturnIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	x, err := a.svc.SetReturn(r.Context(), p.BusinessID, id, returnInput(id, in), outlets)
	purchasingWrite(w, r, http.StatusOK, toGenReturn(x, true), err)
}

func (a apiWithPurchasing) PostPurchasingReturnsReturnIdSend(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingReturnsReturnIdSendParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostPurchasingReturnsReturnIdSendJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	x, err := a.svc.SendReturn(r.Context(), p.BusinessID, id, string(in.Settlement), outlets, purchasingActor(p))
	purchasingWrite(w, r, http.StatusOK, toGenReturn(x, true), err)
}

func (a apiWithPurchasing) PostPurchasingReturnsReturnIdCancel(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingReturnsReturnIdCancelParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	x, err := a.svc.CancelReturn(r.Context(), p.BusinessID, id, outlets, purchasingActor(p))
	purchasingWrite(w, r, http.StatusOK, toGenReturn(x, true), err)
}

func (a apiWithPurchasing) GetPurchasingCredits(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingCreditsParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	f := purchasing.CreditFilter{
		Outlets: outlets, SupplierID: stockUUID(q.SupplierId), OnlyOpen: q.OnlyOpen == nil || *q.OnlyOpen,
		Limit: stockInt(q.Limit), Offset: stockInt(q.Offset),
	}
	items, err := a.svc.Credits(r.Context(), p.BusinessID, f)
	out := make([]gen.PurchasingCredit, 0, len(items))
	for _, c := range items {
		out = append(out, gen.PurchasingCredit{
			Id: c.ID, Number: c.Number, SupplierId: c.SupplierID, SupplierName: c.SupplierName, ReturnId: c.ReturnID, OutletId: c.OutletID,
			Amount: c.Amount, Used: c.Used, Balance: c.Balance, CreatedAt: c.CreatedAt,
		})
	}
	purchasingWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a apiWithPurchasing) PostPurchasingBillsBillIdCredits(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingBillsBillIdCreditsParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostPurchasingBillsBillIdCreditsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	b, err := a.svc.ApplyCredit(r.Context(), p.BusinessID, id, purchasing.CreditUseInput{ID: in.Id, CreditID: in.CreditId, Amount: in.Amount}, outlets, purchasingActor(p))
	purchasingWrite(w, r, http.StatusCreated, toGenBill(b, true), err)
}

func (a apiWithPurchasing) PostPurchasingSuppliersImports(w http.ResponseWriter, r *http.Request, _ gen.PostPurchasingSuppliersImportsParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(MaxBodyBytes); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, err)
			return
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Kirim berkas sebagai multipart/form-data dengan kolom file."))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("file", "required", "Pilih berkas .xlsx atau .csv."))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBodyBytes+1))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if len(data) > MaxBodyBytes {
		httpx.WriteProblem(w, r, apperr.ErrBodyTooLarge)
		return
	}
	in := purchasing.ImportRequest{FileName: hdr.Filename, Data: data, Mode: r.FormValue("mode"), OnExisting: r.FormValue("on_existing")}
	if v := r.FormValue("dry_run"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("dry_run", "invalid", "Isi true atau false."))
			return
		}
		in.DryRun = b
	}
	res, err := a.svc.ImportSuppliers(r.Context(), p.BusinessID, in, purchasingActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.PurchasingSupplierImportResult{
		DryRun: res.DryRun, Committed: res.Committed, Mode: gen.PurchasingSupplierImportResultMode(res.Mode), TotalRows: res.TotalRows,
		ValidRows: res.ValidRows, Created: res.Created, Updated: res.Updated, Skipped: res.Skipped,
		Errors: make([]gen.PurchasingSupplierImportRowError, 0, len(res.Errors)), Rows: make([]gen.PurchasingSupplierImportRow, 0, len(res.Rows)),
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, gen.PurchasingSupplierImportRowError{Row: e.Row, Column: e.Column, Code: e.Code, Message: e.Message})
	}
	for _, row := range res.Rows {
		g := gen.PurchasingSupplierImportRow{Row: row.Row, Action: gen.PurchasingSupplierImportRowAction(row.Action), Name: row.Name}
		if row.SupplierID != nil {
			id := openapi_types.UUID(*row.SupplierID)
			g.SupplierId = &id
		}
		out.Rows = append(out.Rows, g)
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithPurchasing) GetPurchasingSuppliersImportsTemplate(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingSuppliersImportsTemplateParams) {
	if _, _, ok := purchasingCaller(w, r); !ok {
		return
	}
	f, err := a.svc.ImportTemplate(string(deref(q.Format)))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}

func (a apiWithPurchasing) GetPurchasingSuppliersExport(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingSuppliersExportParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	f, err := a.svc.ExportSuppliers(r.Context(), p.BusinessID, string(deref(q.Format)), deref(q.IncludeArchived), purchasingActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}

func reportQuery(outlets []uuid.UUID, from, to *openapi_types.Date, supplier *openapi_types.UUID, group string) purchasing.ReportQuery {
	q := purchasing.ReportQuery{Outlets: outlets, SupplierID: stockUUID(supplier), GroupBy: group}
	if from != nil {
		q.From = from.Time
	}
	if to != nil {
		q.To = to.Time
	}
	return q
}

func (a apiWithPurchasing) GetPurchasingReport(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingReportParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	rep, err := a.svc.Report(r.Context(), p.BusinessID, reportQuery(outlets, q.From, q.To, q.SupplierId, string(deref(q.GroupBy))))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.PurchasingReport{
		From: openapi_types.Date{Time: rep.From}, To: openapi_types.Date{Time: rep.To}, GroupBy: gen.PurchasingReportGroupBy(rep.GroupBy),
		Rows: make([]gen.PurchasingReportRow, 0, len(rep.Rows)), Receipts: rep.Receipts, Purchased: rep.Purchased, Returns: rep.Returns,
		Returned: rep.Returned, Net: rep.Net, Owed: rep.Owed,
	}
	for _, r := range rep.Rows {
		row := gen.PurchasingReportRow{
			Key: r.Key, Label: r.Label, Receipts: r.Receipts, Purchased: r.Purchased, Returns: r.Returns, Returned: r.Returned, Net: r.Net, Owed: r.Owed,
		}
		if r.SupplierID != nil {
			id := openapi_types.UUID(*r.SupplierID)
			row.SupplierId = &id
		}
		out.Rows = append(out.Rows, row)
	}
	purchasingWrite(w, r, http.StatusOK, out, nil)
}

func (a apiWithPurchasing) GetPurchasingReportExport(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingReportExportParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	f, err := a.svc.ExportReport(r.Context(), p.BusinessID, reportQuery(outlets, q.From, q.To, q.SupplierId, string(deref(q.GroupBy))), string(deref(q.Format)))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}
