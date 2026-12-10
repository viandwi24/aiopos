package http

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	catalog "pos/api/internal/core/catalog/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/httpx"
	"pos/api/internal/platform/money"
)

// Price per outlet (PKG-01). Who may call is the route policy's (catalog.manage); the outlet scope is
// checked by the catalog service.

func toGenOutletPrice(p catalog.OutletPrice) gen.OutletPrice {
	return gen.OutletPrice{
		VariantId: p.VariantID, OutletId: p.OutletID, OutletName: p.OutletName, Price: gen.Money(p.Price.Int64()), UpdatedAt: p.UpdatedAt,
	}
}

func (a apiWithCatalog) GetProductsProductIdOutletPrices(w http.ResponseWriter, r *http.Request, productID openapi_types.UUID, _ gen.GetProductsProductIdOutletPricesParams) {
	list, err := a.svc.ListOutletPrices(r.Context(), productID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.OutletPrice, 0, len(list))
	for _, p := range list {
		items = append(items, toGenOutletPrice(p))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (a apiWithCatalog) PutProductsProductIdVariantsVariantIdOutletPricesOutletId(w http.ResponseWriter, r *http.Request, productID, variantID, outletID openapi_types.UUID, _ gen.PutProductsProductIdVariantsVariantIdOutletPricesOutletIdParams) {
	var in gen.PutProductsProductIdVariantsVariantIdOutletPricesOutletIdJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	p, err := a.svc.SetOutletPrice(r.Context(), productID, variantID, outletID, money.IDR(in.Price))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenOutletPrice(p))
}

func (a apiWithCatalog) DeleteProductsProductIdVariantsVariantIdOutletPricesOutletId(w http.ResponseWriter, r *http.Request, productID, variantID, outletID openapi_types.UUID, _ gen.DeleteProductsProductIdVariantsVariantIdOutletPricesOutletIdParams) {
	if err := a.svc.ClearOutletPrice(r.Context(), productID, variantID, outletID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
