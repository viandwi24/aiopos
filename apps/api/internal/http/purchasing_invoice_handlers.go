package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/http/gen"
	purchasing "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// Invoice from a photo or PDF (PAR-22, docs/specs/modules/inventory-purchasing.md "Faktur dari foto"). Who may call is
// the route policy's (purchasing.invoice_ai); the service applies the module switch. Nothing here writes stock.

func toGenInvoice(s purchasing.InvoiceScan) gen.PurchasingInvoiceScan {
	out := gen.PurchasingInvoiceScan{
		Id: s.ID, Status: gen.PurchasingInvoiceScanStatus(s.Status), Provider: s.Provider, Mock: s.Mock, FileName: optText(s.FileName),
		ContentType: gen.PurchasingInvoiceScanContentType(s.ContentType), Bytes: s.Bytes, HasThumb: s.HasThumb,
		SupplierText: optText(s.SupplierText), SupplierId: purchasingNullUUID(s.SupplierID), InvoiceNo: optText(s.InvoiceNo),
		InvoiceDate: optDate(s.InvoiceDate), Total: s.Total, OrderId: purchasingNullUUID(s.OrderID), Error: optText(s.Error),
		DuplicateOf: purchasingNullUUID(s.DuplicateOf), CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt, ConvertedAt: s.ConvertedAt,
		Lines: make([]gen.PurchasingInvoiceLine, 0, len(s.Lines)),
	}
	if s.Width > 0 {
		w, h := s.Width, s.Height
		out.Width, out.Height = &w, &h
	}
	for _, l := range s.Lines {
		g := gen.PurchasingInvoiceLine{
			Id: l.ID, Name: l.Name, Qty: l.Qty, Unit: optText(l.Unit), UnitCost: l.UnitCost, ItemId: purchasingNullUUID(l.ItemID),
			ItemName: optText(l.ItemName), Suggested: l.Suggested, Skip: l.Skip, LineTotal: l.LineTotal,
		}
		if l.Kind != "" {
			k := gen.PurchasingInvoiceLineKind(l.Kind)
			g.Kind = &k
		}
		out.Lines = append(out.Lines, g)
	}
	return out
}

func (a apiWithPurchasing) GetPurchasingInvoiceScansConfig(w http.ResponseWriter, r *http.Request, _ gen.GetPurchasingInvoiceScansConfigParams) {
	if _, _, ok := purchasingCaller(w, r); !ok {
		return
	}
	c := a.svc.InvoiceConfig(r.Context())
	purchasingWrite(w, r, http.StatusOK, gen.PurchasingInvoiceConfig{
		Provider: gen.PurchasingInvoiceConfigProvider(c.Provider), Enabled: c.Enabled, Mock: c.Mock,
		MaxImageBytes: c.MaxImageBytes, MaxPdfBytes: c.MaxPDFBytes,
	}, nil)
}

func (a apiWithPurchasing) GetPurchasingInvoiceScans(w http.ResponseWriter, r *http.Request, q gen.GetPurchasingInvoiceScansParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	status := ""
	if q.Status != nil {
		status = string(*q.Status)
	}
	items, err := a.svc.InvoiceScans(r.Context(), p.BusinessID, status, stockInt(q.Limit), stockInt(q.Offset))
	out := make([]gen.PurchasingInvoiceScan, 0, len(items))
	for _, s := range items {
		out = append(out, toGenInvoice(s))
	}
	purchasingWrite(w, r, http.StatusOK, map[string]any{"items": out}, err)
}

func (a apiWithPurchasing) PostPurchasingInvoiceScans(w http.ResponseWriter, r *http.Request, _ gen.PostPurchasingInvoiceScansParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, apperr.ErrBodyTooLarge)
			return
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Kirim berkas sebagai multipart/form-data dengan kolom file."))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	in := purchasing.InvoiceUpload{}
	if v := r.FormValue("id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("id", "invalid", "Bukan UUID."))
			return
		}
		in.ID = id
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("file", "required", "Pilih foto JPEG atau PNG, atau PDF."))
		return
	}
	defer f.Close()
	// The declared type is never looked at: the service reads the first bytes. The name is only shown back.
	in.FileName = hdr.Filename
	cfg := a.svc.InvoiceConfig(r.Context())
	limit := max(cfg.MaxImageBytes, cfg.MaxPDFBytes)
	if in.Data, err = io.ReadAll(io.LimitReader(f, limit+1)); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.UploadInvoice(r.Context(), p.BusinessID, in, purchasingActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	purchasingWrite(w, r, http.StatusCreated, toGenInvoice(s), nil)
}

func (a apiWithPurchasing) GetPurchasingInvoiceScansScanId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetPurchasingInvoiceScansScanIdParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	s, err := a.svc.InvoiceScan(r.Context(), p.BusinessID, id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	purchasingWrite(w, r, http.StatusOK, toGenInvoice(s), nil)
}

func (a apiWithPurchasing) PutPurchasingInvoiceScansScanId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutPurchasingInvoiceScansScanIdParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutPurchasingInvoiceScansScanIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rv := purchasing.InvoiceReview{
		SupplierText: stockStr(in.SupplierText), InvoiceNo: stockStr(in.InvoiceNo), InvoiceDate: purchasingDate(in.InvoiceDate),
		Lines: make([]purchasing.InvoiceLineInput, 0, len(in.Lines)),
	}
	if in.SupplierId != nil {
		rv.SupplierID = uuid.NullUUID{UUID: *in.SupplierId, Valid: true}
	}
	for _, l := range in.Lines {
		li := purchasing.InvoiceLineInput{Name: l.Name, Qty: l.Qty, Unit: stockStr(l.Unit), UnitCost: l.UnitCost, Skip: l.Skip != nil && *l.Skip}
		if l.Id != nil {
			li.ID = *l.Id
		}
		if l.ItemId != nil {
			li.ItemID = *l.ItemId
		}
		if l.Kind != nil {
			li.Kind = string(*l.Kind)
		}
		rv.Lines = append(rv.Lines, li)
	}
	s, err := a.svc.ReviewInvoice(r.Context(), p.BusinessID, id, rv)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	purchasingWrite(w, r, http.StatusOK, toGenInvoice(s), nil)
}

func (a apiWithPurchasing) GetPurchasingInvoiceScansScanIdFile(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetPurchasingInvoiceScansScanIdFileParams) {
	a.serveInvoice(w, r, id, false)
}

func (a apiWithPurchasing) GetPurchasingInvoiceScansScanIdThumb(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetPurchasingInvoiceScansScanIdThumbParams) {
	a.serveInvoice(w, r, id, true)
}

func (a apiWithPurchasing) serveInvoice(w http.ResponseWriter, r *http.Request, id uuid.UUID, thumb bool) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	c, err := a.svc.OpenInvoiceFile(r.Context(), p.BusinessID, id, thumb)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	defer c.Body.Close()
	writeInvoiceFile(w, c)
	_, _ = io.Copy(w, c.Body)
}

// writeInvoiceFile sends an uploaded invoice. An image is shown inline; a PDF is always an attachment, so no browser
// opens it in the page of the app, and a sandboxing policy plus nosniff cover a browser that does. The file name in the
// header is fixed: nothing the user typed reaches a header.
func writeInvoiceFile(w http.ResponseWriter, c platform.FileContent) {
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Type", c.ContentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	if c.ContentType == purchasing.TypePDF {
		h.Set("Content-Disposition", `attachment; filename="faktur.pdf"`)
	} else {
		h.Set("Content-Disposition", `inline; filename="faktur"`)
	}
	if c.Size > 0 {
		h.Set("Content-Length", strconv.FormatInt(c.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
}

func (a apiWithPurchasing) PostPurchasingInvoiceScansScanIdOrder(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingInvoiceScansScanIdOrderParams) {
	p, outlets, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostPurchasingInvoiceScansScanIdOrderJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	scan, order, err := a.svc.ConvertInvoice(r.Context(), p.BusinessID, id, purchasing.InvoiceConvert{
		OrderID: in.OrderId, OutletID: in.OutletId, ExpectedDate: purchasingDate(in.ExpectedDate), Note: stockStr(in.Note),
	}, outlets, purchasingActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	purchasingWrite(w, r, http.StatusCreated, map[string]any{"scan": toGenInvoice(scan), "order": toGenOrder(order, true)}, nil)
}

func (a apiWithPurchasing) PostPurchasingInvoiceScansScanIdDiscard(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostPurchasingInvoiceScansScanIdDiscardParams) {
	p, _, ok := purchasingCaller(w, r)
	if !ok {
		return
	}
	s, err := a.svc.DiscardInvoice(r.Context(), p.BusinessID, id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	purchasingWrite(w, r, http.StatusOK, toGenInvoice(s), nil)
}
