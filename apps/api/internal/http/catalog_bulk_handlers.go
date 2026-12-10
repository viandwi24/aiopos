package http

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"

	catalog "pos/api/internal/core/catalog/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// Export, bulk actions and edit-by-import of products (PAR-05). Who may call is the route policy's
// (catalog.manage); the business is the principal's.

func (a apiWithCatalog) GetProductsExport(w http.ResponseWriter, r *http.Request, p gen.GetProductsExportParams) {
	data, ctype, name, err := a.svc.ExportProducts(r.Context(), catalog.ExportRequest{
		Format: string(deref(p.Format)), IncludeArchived: deref(p.IncludeArchived),
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// bulkBody is decoded here, not through the generated type: a null category or minimum stock
// ("clear it") must differ from a key that was not sent.
type bulkBody struct {
	IDs     []uuid.UUID `json:"ids"`
	Action  string      `json:"action"`
	Payload struct {
		CategoryID catalog.Optional[*uuid.UUID] `json:"category_id"`
		Mode       string                       `json:"mode"`
		Value      int64                        `json:"value"`
		MinStock   catalog.Optional[*string]    `json:"min_stock"`
	} `json:"payload"`
}

func (a apiWithCatalog) PostProductsBulk(w http.ResponseWriter, r *http.Request, _ gen.PostProductsBulkParams) {
	var in bulkBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if in.Action == "" {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("action", "required", "Wajib diisi."))
		return
	}
	res, err := a.svc.BulkProducts(r.Context(), catalog.BulkRequest{
		IDs: in.IDs, Action: in.Action,
		Payload: catalog.BulkPayload{CategoryID: in.Payload.CategoryID, Mode: in.Payload.Mode, Value: in.Payload.Value, MinStock: in.Payload.MinStock},
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.ProductBulkResult{
		Action: res.Action, Requested: res.Requested, Changed: res.Changed, Unchanged: res.Unchanged, Failed: res.Failed,
		Items: make([]gen.ProductBulkItem, 0, len(res.Items)),
	}
	for _, it := range res.Items {
		item := gen.ProductBulkItem{Id: it.ID, Status: gen.ProductBulkItemStatus(it.Status)}
		if it.Code != "" {
			code, msg := it.Code, it.Message
			item.Code, item.Message = &code, &msg
		}
		out.Items = append(out.Items, item)
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}
