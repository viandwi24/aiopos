package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	bundles "pos/api/internal/modules/bundles/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// bundlesHandlers serves the admin side of the module retail.bundles (PAR-17). Who may call is the route policy's
// (catalog.manage); the module being on is the service's (409 module_not_active).
type bundlesHandlers struct {
	svc bundles.Service
}

// apiWithBundles puts the bundles handlers over the rest of the API (see apiWithAuth).
type apiWithBundles struct {
	gen.ServerInterface
	*bundlesHandlers
}

func (h *bundlesHandlers) actor(w http.ResponseWriter, r *http.Request) (uuid.UUID, bundles.Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return uuid.Nil, bundles.Actor{}, false
	}
	return p.BusinessID, bundles.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: true},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: true},
	}, true
}

func (h *bundlesHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

func bundleView(b bundles.Bundle) gen.BundlesBundle {
	out := gen.BundlesBundle{
		ProductId: b.ProductID, ProductName: b.ProductName, Price: b.Price, TrackStock: b.TrackStock,
		Available: b.Available, CostTotal: b.CostTotal, CostComplete: b.CostComplete,
		Components: make([]gen.BundlesComponent, 0, len(b.Components)),
	}
	for _, c := range b.Components {
		out.Components = append(out.Components, gen.BundlesComponent{
			VariantId: c.VariantID, Qty: int(c.Qty), ProductName: c.ProductName, VariantName: c.VariantName, Sku: c.SKU,
			Cost: c.Cost, TrackStock: c.TrackStock, OnHand: c.OnHand,
		})
	}
	return out
}

func (a apiWithBundles) GetBundles(w http.ResponseWriter, r *http.Request, _ gen.GetBundlesParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	rows, err := a.svc.List(r.Context(), biz)
	items := make([]gen.BundlesBundle, 0, len(rows))
	for _, b := range rows {
		items = append(items, bundleView(b))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithBundles) GetBundlesProductId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetBundlesProductIdParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	b, err := a.svc.Get(r.Context(), biz, id)
	a.reply(w, r, http.StatusOK, bundleView(b), err)
}

func (a apiWithBundles) PutBundlesProductId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutBundlesProductIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.BundlesBundleInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	comps := make([]bundles.ComponentInput, 0, len(in.Components))
	for _, c := range in.Components {
		comps = append(comps, bundles.ComponentInput{VariantID: c.VariantId, Qty: int32(c.Qty)})
	}
	b, err := a.svc.Put(r.Context(), biz, id, comps, by)
	a.reply(w, r, http.StatusOK, bundleView(b), err)
}

func (a apiWithBundles) DeleteBundlesProductId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.DeleteBundlesProductIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	if err := a.svc.Remove(r.Context(), biz, id, by); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.WriteHeader(http.StatusNoContent)
}
