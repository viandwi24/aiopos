package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"pos/api/internal/http/gen"
	loyaltyapi "pos/api/internal/modules/loyalty/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
	"pos/api/internal/platform/sheetfile"
)

// Promo file (PAR-23): import, template and export of the promos of the module loyalty.promo. Who may call is
// the route policy's (loyalty.manage); the module being on is the service's.

func (a apiWithLoyalty) PostLoyaltyPromosImport(w http.ResponseWriter, r *http.Request, _ gen.PostLoyaltyPromosImportParams) {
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
	in := loyaltyapi.PromosImportRequest{FileName: hdr.Filename, Data: data}
	if v := r.FormValue("dry_run"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("dry_run", "invalid", "Isi true atau false."))
			return
		}
		in.DryRun = b
	}
	res, err := a.svc.ImportPromos(r.Context(), biz, in, by)
	out := gen.LoyaltyPromosImportResult{
		DryRun: res.DryRun, Committed: res.Committed, TotalRows: res.TotalRows, Created: res.Created, Updated: res.Updated,
		Unchanged: res.Unchanged, Errors: make([]gen.LoyaltyPointsImportError, 0, len(res.Errors)),
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, gen.LoyaltyPointsImportError{Row: e.Row, Column: e.Column, Code: e.Code, Message: e.Message})
	}
	a.reply(w, r, http.StatusOK, out, err)
}

// promoTemplateRows is the example of the template: a lunch happy hour of 10 percent. The numbers are only an
// example in a file the owner edits; nothing is stored until they import it.
var promoTemplateRows = [][]any{
	{"Promo makan siang", "ya", "2026-01-01", "2026-01-31", "sen-jum", "11:00", "14:00", int64(30000), "tidak", "pesanan", nil, nil, "persen", "10"},
}

func writePromoTable(w http.ResponseWriter, r *http.Request, table sheetfile.Table, format *string, baseName string) {
	if format != nil && *format == "csv" {
		data, err := sheetfile.CSV(table)
		if err != nil {
			httpx.WriteProblem(w, r, err)
			return
		}
		writeFile(w, data, "text/csv; charset=utf-8", baseName+".csv")
		return
	}
	data, err := sheetfile.XLSX(table)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, data, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", baseName+".xlsx")
}

func (a apiWithLoyalty) GetLoyaltyPromosImportTemplate(w http.ResponseWriter, r *http.Request, p gen.GetLoyaltyPromosImportTemplateParams) {
	if _, _, ok := a.actor(w, r); !ok {
		return
	}
	var format *string
	if p.Format != nil {
		f := string(*p.Format)
		format = &f
	}
	writePromoTable(w, r, sheetfile.Table{Title: "Promo", Headers: loyaltyapi.PromosTemplateHeaders, Rows: promoTemplateRows}, format, "templat-impor-promo")
}

func (a apiWithLoyalty) GetLoyaltyPromosExport(w http.ResponseWriter, r *http.Request, p gen.GetLoyaltyPromosExportParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	ex, err := a.svc.ExportPromos(r.Context(), biz)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var format *string
	if p.Format != nil {
		f := string(*p.Format)
		format = &f
	}
	writePromoTable(w, r, sheetfile.Table{Title: "Promo", Headers: ex.Headers, Rows: ex.Rows}, format, "promo")
}
