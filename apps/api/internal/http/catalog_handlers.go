package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	catalog "pos/api/internal/core/catalog/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/httpx"
	"pos/api/internal/platform/money"
)

// catalogHandlers serves the catalog operations of the contract. Handlers only decode, call the
// catalog service and encode; permissions are decided by the route policy table, and the business
// comes from the principal in the context.
type catalogHandlers struct {
	svc catalog.Service
}

// apiWithCatalog puts the catalog handlers over the rest of the API (see apiWithAuth).
type apiWithCatalog struct {
	gen.ServerInterface
	*catalogHandlers
}

func (a apiWithCatalog) GetCategories(w http.ResponseWriter, r *http.Request, p gen.GetCategoriesParams) {
	a.listCategories(w, r, p)
}
func (a apiWithCatalog) PostCategories(w http.ResponseWriter, r *http.Request, _ gen.PostCategoriesParams) {
	a.createCategory(w, r)
}
func (a apiWithCatalog) PatchCategoriesCategoryId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchCategoriesCategoryIdParams) {
	a.updateCategory(w, r, id)
}
func (a apiWithCatalog) GetProducts(w http.ResponseWriter, r *http.Request, p gen.GetProductsParams) {
	a.listProducts(w, r, p)
}
func (a apiWithCatalog) PostProducts(w http.ResponseWriter, r *http.Request, _ gen.PostProductsParams) {
	a.createProduct(w, r)
}
func (a apiWithCatalog) GetProductsProductId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetProductsProductIdParams) {
	a.getProduct(w, r, id)
}
func (a apiWithCatalog) PatchProductsProductId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, p gen.PatchProductsProductIdParams) {
	a.updateProduct(w, r, id, deref(p.IfMatch))
}
func (a apiWithCatalog) PostProductsProductIdVariants(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostProductsProductIdVariantsParams) {
	a.addVariant(w, r, id)
}
func (a apiWithCatalog) PatchProductsProductIdVariantsVariantId(w http.ResponseWriter, r *http.Request, pid, vid openapi_types.UUID, p gen.PatchProductsProductIdVariantsVariantIdParams) {
	a.updateVariant(w, r, pid, vid, deref(p.IfMatch))
}

func deref[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

func toMoney(m *gen.Money) *money.IDR {
	if m == nil {
		return nil
	}
	v := money.IDR(*m)
	return &v
}

func toGenCategory(c catalog.Category) gen.Category {
	return gen.Category{Id: c.ID, Name: c.Name, Sort: int(c.Sort), Archived: c.Archived}
}

func toGenProduct(p catalog.Product) gen.Product {
	out := gen.Product{
		Id: p.ID, Name: p.Name, CategoryId: p.CategoryID, Kind: gen.ProductKind(p.Kind),
		TrackStock: p.TrackStock, TaxExempt: p.TaxExempt, FeeFlag: &p.FeeFlag, Archived: p.Archived, UpdatedAt: p.UpdatedAt,
		ModifierGroupIds: p.ModifierGroupIDs, Variants: make([]gen.Variant, 0, len(p.Variants)),
		ImageFileId: p.ImageFileID,
	}
	for _, v := range p.Variants {
		gv := gen.Variant{
			Id: v.ID, Name: v.Name, IsDefault: v.IsDefault, Sku: v.SKU, Barcode: v.Barcode,
			Price: v.Price.Int64(), Archived: v.Archived,
		}
		if v.Cost != nil {
			c := v.Cost.Int64()
			gv.Cost = &c
		}
		out.Variants = append(out.Variants, gv)
	}
	return out
}

// writeProduct sends a product with its ETag, which a later PATCH sends back as If-Match.
func writeProduct(w http.ResponseWriter, r *http.Request, status int, p catalog.Product) {
	w.Header().Set("ETag", p.ETag())
	httpx.WriteJSON(w, r, status, toGenProduct(p))
}

func (h *catalogHandlers) listCategories(w http.ResponseWriter, r *http.Request, p gen.GetCategoriesParams) {
	cats, err := h.svc.ListCategories(r.Context(), deref(p.IncludeArchived))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.Category, 0, len(cats))
	for _, c := range cats {
		items = append(items, toGenCategory(c))
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (h *catalogHandlers) createCategory(w http.ResponseWriter, r *http.Request) {
	var in gen.CreateCategoryRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := h.svc.CreateCategory(r.Context(), catalog.CreateCategory{ID: in.Id, Name: in.Name, Sort: int32(deref(in.Sort))})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusCreated, toGenCategory(c))
}

func (h *catalogHandlers) updateCategory(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var in struct {
		Name     catalog.Optional[string] `json:"name"`
		Sort     catalog.Optional[int32]  `json:"sort"`
		Archived catalog.Optional[bool]   `json:"archived"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c, err := h.svc.UpdateCategory(r.Context(), id, catalog.UpdateCategory{Name: in.Name, Sort: in.Sort, Archived: in.Archived})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toGenCategory(c))
}

func (h *catalogHandlers) listProducts(w http.ResponseWriter, r *http.Request, p gen.GetProductsParams) {
	page, err := h.svc.ListProducts(r.Context(), catalog.ListFilter{
		Query: deref(p.Q), CategoryID: p.CategoryId, SKU: deref(p.Sku),
		IncludeArchived: deref(p.IncludeArchived), Limit: deref(p.Limit), Cursor: deref(p.Cursor),
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.Product, 0, len(page.Items))
	for _, it := range page.Items {
		items = append(items, toGenProduct(it))
	}
	var next *string
	if page.NextCursor != "" {
		next = &page.NextCursor
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

func (h *catalogHandlers) getProduct(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	p, err := h.svc.GetProduct(r.Context(), id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeProduct(w, r, http.StatusOK, p)
}

func (h *catalogHandlers) createProduct(w http.ResponseWriter, r *http.Request) {
	var in gen.CreateProductRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	p, err := h.svc.CreateProduct(r.Context(), catalog.CreateProduct{
		ID: in.Id, Name: in.Name, Price: money.IDR(in.Price), CategoryID: in.CategoryId, Cost: toMoney(in.Cost),
		SKU: deref(in.Sku), Barcode: deref(in.Barcode), Kind: string(deref(in.Kind)),
		TrackStock: in.TrackStock, TaxExempt: deref(in.TaxExempt), FeeFlag: deref(in.FeeFlag),
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeProduct(w, r, http.StatusCreated, p)
}

func (h *catalogHandlers) updateProduct(w http.ResponseWriter, r *http.Request, id uuid.UUID, ifMatch string) {
	var in struct {
		Name       catalog.Optional[string]     `json:"name"`
		CategoryID catalog.Optional[*uuid.UUID] `json:"category_id"`
		Kind       catalog.Optional[string]     `json:"kind"`
		TrackStock catalog.Optional[bool]       `json:"track_stock"`
		TaxExempt  catalog.Optional[bool]       `json:"tax_exempt"`
		FeeFlag    catalog.Optional[bool]       `json:"fee_flag"`
		Archived   catalog.Optional[bool]       `json:"archived"`
		ImageFile  catalog.Optional[*uuid.UUID] `json:"image_file_id"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	p, err := h.svc.UpdateProduct(r.Context(), id, ifMatch, catalog.UpdateProduct{
		Name: in.Name, CategoryID: in.CategoryID, Kind: in.Kind, TrackStock: in.TrackStock,
		TaxExempt: in.TaxExempt, FeeFlag: in.FeeFlag, Archived: in.Archived, ImageFileID: in.ImageFile,
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeProduct(w, r, http.StatusOK, p)
}

func (h *catalogHandlers) addVariant(w http.ResponseWriter, r *http.Request, productID uuid.UUID) {
	var in gen.CreateVariantRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	p, err := h.svc.AddVariant(r.Context(), productID, catalog.CreateVariant{
		ID: in.Id, Name: in.Name, Price: money.IDR(in.Price), Cost: toMoney(in.Cost),
		SKU: deref(in.Sku), Barcode: deref(in.Barcode),
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeProduct(w, r, http.StatusCreated, p)
}

func (h *catalogHandlers) updateVariant(w http.ResponseWriter, r *http.Request, productID, variantID uuid.UUID, ifMatch string) {
	var in struct {
		Name     catalog.Optional[string]     `json:"name"`
		Price    catalog.Optional[money.IDR]  `json:"price"`
		Cost     catalog.Optional[*money.IDR] `json:"cost"`
		SKU      catalog.Optional[string]     `json:"sku"`
		Barcode  catalog.Optional[*string]    `json:"barcode"`
		Archived catalog.Optional[bool]       `json:"archived"`
	}
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	p, err := h.svc.UpdateVariant(r.Context(), productID, variantID, ifMatch, catalog.UpdateVariant{
		Name: in.Name, Price: in.Price, Cost: in.Cost, SKU: in.SKU, Barcode: in.Barcode, Archived: in.Archived,
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeProduct(w, r, http.StatusOK, p)
}
