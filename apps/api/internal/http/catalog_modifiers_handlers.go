package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	catalog "pos/api/internal/core/catalog/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
	"pos/api/internal/platform/money"
)

// Option groups (CORE-09) and product import (CORE-10): same rules as catalog_handlers.go.

func (a apiWithCatalog) GetModifierGroups(w http.ResponseWriter, r *http.Request, p gen.GetModifierGroupsParams) {
	gs, err := a.svc.ListModifierGroups(r.Context(), deref(p.IncludeArchived))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.ModifierGroup, 0, len(gs))
	for _, g := range gs {
		items = append(items, toGenGroup(g))
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (a apiWithCatalog) GetModifierGroupsGroupId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetModifierGroupsGroupIdParams) {
	g, err := a.svc.GetModifierGroup(r.Context(), id)
	writeGroup(w, r, http.StatusOK, g, err)
}

func (a apiWithCatalog) PostModifierGroups(w http.ResponseWriter, r *http.Request, _ gen.PostModifierGroupsParams) {
	var in gen.CreateModifierGroupRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c := catalog.CreateModifierGroup{
		ID: in.Id, Name: in.Name, MinSelect: deref(in.MinSelect), MaxSelect: deref(in.MaxSelect), Sort: int32(deref(in.Sort)),
	}
	for _, o := range deref(in.Options) {
		c.Options = append(c.Options, catalog.CreateModifierOption{ID: o.Id, Name: o.Name, PriceDelta: money.IDR(deref(o.PriceDelta))})
	}
	g, err := a.svc.CreateModifierGroup(r.Context(), c)
	writeGroup(w, r, http.StatusCreated, g, err)
}

func (a apiWithCatalog) PatchModifierGroupsGroupId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchModifierGroupsGroupIdParams) {
	var in struct {
		Name      catalog.Optional[string] `json:"name"`
		MinSelect catalog.Optional[int]    `json:"min_select"`
		MaxSelect catalog.Optional[int]    `json:"max_select"`
		Sort      catalog.Optional[int32]  `json:"sort"`
		Archived  catalog.Optional[bool]   `json:"archived"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	g, err := a.svc.UpdateModifierGroup(r.Context(), id, catalog.UpdateModifierGroup{
		Name: in.Name, MinSelect: in.MinSelect, MaxSelect: in.MaxSelect, Sort: in.Sort, Archived: in.Archived,
	})
	writeGroup(w, r, http.StatusOK, g, err)
}

func (a apiWithCatalog) PostModifierGroupsGroupIdOptions(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostModifierGroupsGroupIdOptionsParams) {
	var in gen.CreateModifierOptionRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	g, err := a.svc.AddModifierOption(r.Context(), id, catalog.CreateModifierOption{
		ID: in.Id, Name: in.Name, PriceDelta: money.IDR(deref(in.PriceDelta)),
	})
	writeGroup(w, r, http.StatusCreated, g, err)
}

func (a apiWithCatalog) PatchModifierGroupsGroupIdOptionsOptionId(w http.ResponseWriter, r *http.Request, gid, oid openapi_types.UUID, _ gen.PatchModifierGroupsGroupIdOptionsOptionIdParams) {
	var in struct {
		Name       catalog.Optional[string]    `json:"name"`
		PriceDelta catalog.Optional[money.IDR] `json:"price_delta"`
		Sort       catalog.Optional[int32]     `json:"sort"`
		Archived   catalog.Optional[bool]      `json:"archived"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	g, err := a.svc.UpdateModifierOption(r.Context(), gid, oid, catalog.UpdateModifierOption{
		Name: in.Name, PriceDelta: in.PriceDelta, Sort: in.Sort, Archived: in.Archived,
	})
	writeGroup(w, r, http.StatusOK, g, err)
}

func (a apiWithCatalog) PutProductsProductIdModifierGroups(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, p gen.PutProductsProductIdModifierGroupsParams) {
	var in gen.PutProductsProductIdModifierGroupsJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if in.GroupIds == nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("group_ids", "required", "Wajib diisi; kirim [] untuk melepas semua."))
		return
	}
	prod, err := a.svc.SetProductModifierGroups(r.Context(), id, deref(p.IfMatch), in.GroupIds)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeProduct(w, r, http.StatusOK, prod)
}

func (a apiWithCatalog) PostProductsImports(w http.ResponseWriter, r *http.Request, _ gen.PostProductsImportsParams) {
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
	in := catalog.ImportRequest{
		FileName: hdr.Filename, Data: data, Mode: r.FormValue("mode"), OnExisting: r.FormValue("on_existing"),
	}
	if v := r.FormValue("dry_run"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("dry_run", "invalid", "Isi true atau false."))
			return
		}
		in.DryRun = b
	}
	if v := r.FormValue("outlet_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("outlet_id", "invalid", "Bukan UUID."))
			return
		}
		in.OutletID = &id
	}
	res, err := a.svc.ImportProducts(r.Context(), in)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toGenImport(res))
}

func (a apiWithCatalog) GetProductsImportsTemplate(w http.ResponseWriter, r *http.Request, p gen.GetProductsImportsTemplateParams) {
	data, ctype, name, err := a.svc.ImportTemplate(string(deref(p.Format)))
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

func toGenGroup(g catalog.ModifierGroup) gen.ModifierGroup {
	out := gen.ModifierGroup{
		Id: g.ID, Name: g.Name, MinSelect: g.MinSelect, MaxSelect: g.MaxSelect, Sort: int(g.Sort),
		Archived: g.Archived, UpdatedAt: g.UpdatedAt, Options: make([]gen.ModifierOption, 0, len(g.Options)),
	}
	for _, o := range g.Options {
		out.Options = append(out.Options, gen.ModifierOption{
			Id: o.ID, Name: o.Name, PriceDelta: o.PriceDelta.Int64(), Sort: int(o.Sort), Archived: o.Archived,
		})
	}
	return out
}

func writeGroup(w http.ResponseWriter, r *http.Request, status int, g catalog.ModifierGroup, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, status, toGenGroup(g))
}

func toGenImport(res catalog.ImportResult) gen.ProductImportResult {
	out := gen.ProductImportResult{
		ImportId: res.ImportID, DryRun: res.DryRun, Committed: res.Committed, Mode: gen.ProductImportResultMode(res.Mode),
		TotalRows: res.TotalRows, ValidRows: res.ValidRows, Created: res.Created, Updated: res.Updated, Skipped: res.Skipped,
		Errors: make([]gen.ProductImportRowError, 0, len(res.Errors)), Rows: make([]gen.ProductImportRow, 0, len(res.Rows)),
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, gen.ProductImportRowError{Row: e.Row, Column: e.Column, Code: e.Code, Message: e.Message})
	}
	for _, r := range res.Rows {
		out.Rows = append(out.Rows, gen.ProductImportRow{
			Row: r.Row, Action: gen.ProductImportRowAction(r.Action), Name: r.Name, Sku: r.SKU, ProductId: r.ProductID,
		})
	}
	return out
}
