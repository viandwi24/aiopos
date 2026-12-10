package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	customers "pos/api/internal/core/customers/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// Excel import and export of customers (PAR-04). Who may call is the route policy's
// (customer.manage); the limit column's extra permission is the service's.

func (a apiWithCustomers) transfer(w http.ResponseWriter, r *http.Request) (customers.Transfer, bool) {
	t, ok := a.svc.(customers.Transfer)
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrNotImplemented)
	}
	return t, ok
}

func writeFile(w http.ResponseWriter, data []byte, contentType, fileName string) {
	noStore(w)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+fileName+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (a apiWithCustomers) PostCustomersImports(w http.ResponseWriter, r *http.Request, _ gen.PostCustomersImportsParams) {
	t, ok := a.transfer(w, r)
	if !ok {
		return
	}
	biz, by, ok := a.actor(w, r)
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
	in := customers.ImportRequest{FileName: hdr.Filename, Data: data, Mode: r.FormValue("mode"), OnExisting: r.FormValue("on_existing")}
	if v := r.FormValue("dry_run"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("dry_run", "invalid", "Isi true atau false."))
			return
		}
		in.DryRun = b
	}
	res, err := t.ImportCustomers(r.Context(), biz, in, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.CustomerImportResult{
		ImportId: res.ImportID, DryRun: res.DryRun, Committed: res.Committed, Mode: gen.CustomerImportResultMode(res.Mode),
		TotalRows: res.TotalRows, ValidRows: res.ValidRows, Created: res.Created, Updated: res.Updated, Skipped: res.Skipped,
		Errors: make([]gen.CustomerImportRowError, 0, len(res.Errors)), Rows: make([]gen.CustomerImportRow, 0, len(res.Rows)),
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, gen.CustomerImportRowError{Row: e.Row, Column: e.Column, Code: e.Code, Message: e.Message})
	}
	for _, row := range res.Rows {
		out.Rows = append(out.Rows, gen.CustomerImportRow{
			Row: row.Row, Action: gen.CustomerImportRowAction(row.Action), Name: row.Name, Phone: row.Phone, CustomerId: row.CustomerID,
		})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithCustomers) GetCustomersImportsTemplate(w http.ResponseWriter, r *http.Request, p gen.GetCustomersImportsTemplateParams) {
	t, ok := a.transfer(w, r)
	if !ok {
		return
	}
	f, err := t.ImportTemplate(string(deref(p.Format)))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}

func (a apiWithCustomers) GetCustomersExport(w http.ResponseWriter, r *http.Request, p gen.GetCustomersExportParams) {
	t, ok := a.transfer(w, r)
	if !ok {
		return
	}
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	f, err := t.ExportCustomers(r.Context(), biz, string(deref(p.Format)), deref(p.IncludeArchived), by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, f.Data, f.ContentType, f.FileName)
}
