package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	stock "pos/api/internal/core/stock/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// Stock import (PAR-05). Who may call is the route policy's (stock.adjust); the outlet scope is
// applied here, the rest is the service's.

func (a apiWithStock) PostStockImports(w http.ResponseWriter, r *http.Request, _ gen.PostStockImportsParams) {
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
	outlet, err := uuid.Parse(r.FormValue("outlet_id"))
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("outlet_id", "invalid", "Pilih outlet."))
		return
	}
	in := stock.ImportRequest{FileName: hdr.Filename, Data: data, OutletID: outlet, Mode: r.FormValue("mode")}
	if v := r.FormValue("dry_run"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("dry_run", "invalid", "Isi true atau false."))
			return
		}
		in.DryRun = b
	}
	oid := outlet
	p, _, ok := stockCaller(w, r, (*openapi_types.UUID)(&oid))
	if !ok {
		return
	}
	res, err := a.svc.ImportAdjustments(r.Context(), p.BusinessID, in, stockActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.StockImportResult{
		ImportId: res.ImportID, DryRun: res.DryRun, Committed: res.Committed, Mode: gen.StockImportResultMode(res.Mode),
		TotalRows: res.TotalRows, ValidRows: res.ValidRows, Adjusted: res.Adjusted, Skipped: res.Skipped,
		Errors: make([]gen.StockImportRowError, 0, len(res.Errors)), Rows: make([]gen.StockImportRow, 0, len(res.Rows)),
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, gen.StockImportRowError{Row: e.Row, Column: e.Column, Code: e.Code, Message: e.Message})
	}
	for _, row := range res.Rows {
		out.Rows = append(out.Rows, gen.StockImportRow{
			Row: row.Row, Action: gen.StockImportRowAction(row.Action), Sku: row.SKU, ProductName: row.ProductName,
			VariantName: row.VariantName, Before: row.Before, Delta: row.Delta, After: row.After,
		})
	}
	writeStock(w, r, http.StatusOK, out, nil)
}

func (a apiWithStock) GetStockImportsTemplate(w http.ResponseWriter, r *http.Request, p gen.GetStockImportsTemplateParams) {
	format := ""
	if p.Format != nil {
		format = string(*p.Format)
	}
	data, ctype, name, err := a.svc.ImportTemplate(format)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
