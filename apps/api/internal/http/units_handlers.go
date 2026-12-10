package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	units "pos/api/internal/modules/units/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// unitsHandlers serves the admin side of the module retail.units (PAR-06). Who may call is the route policy's
// (catalog.manage); the module being on is the service's (409 module_not_active).
type unitsHandlers struct {
	svc units.Service
}

// apiWithUnits puts the units handlers over the rest of the API (see apiWithAuth).
type apiWithUnits struct {
	gen.ServerInterface
	*unitsHandlers
}

func (h *unitsHandlers) actor(w http.ResponseWriter, r *http.Request) (uuid.UUID, units.Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return uuid.Nil, units.Actor{}, false
	}
	return p.BusinessID, units.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: true},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: true},
	}, true
}

func (h *unitsHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

func unitsTiersOut(in []units.Tier) []gen.UnitsTier {
	out := make([]gen.UnitsTier, 0, len(in))
	for _, t := range in {
		out = append(out, gen.UnitsTier{MinQtyMilli: t.MinQtyMilli, Price: t.Price})
	}
	return out
}

func unitsTiersIn(in *[]gen.UnitsTier) []units.Tier {
	if in == nil {
		return nil
	}
	out := make([]units.Tier, 0, len(*in))
	for _, t := range *in {
		out = append(out, units.Tier{MinQtyMilli: t.MinQtyMilli, Price: t.Price})
	}
	return out
}

func unitsVariantView(v units.VariantUnits) gen.UnitsVariant {
	out := gen.UnitsVariant{
		VariantId: v.VariantID, ProductId: v.ProductID, ProductName: v.ProductName, VariantName: v.VariantName, Sku: v.SKU,
		BasePrice: v.BasePrice, Configured: v.Configured, BaseUnit: v.BaseUnit, BaseTiers: unitsTiersOut(v.BaseTiers),
		Units: make([]gen.UnitsUnit, 0, len(v.Units)),
	}
	for _, u := range v.Units {
		prices := make([]gen.UnitsOutletPrice, 0, len(u.OutletPrices))
		for _, op := range u.OutletPrices {
			prices = append(prices, gen.UnitsOutletPrice{OutletId: op.OutletID, Price: op.Price})
		}
		out.Units = append(out.Units, gen.UnitsUnit{
			Id: u.ID, Name: u.Name, FactorMilli: u.FactorMilli, Price: u.Price, Barcode: u.Barcode, Tiers: unitsTiersOut(u.Tiers),
			OutletPrices: &prices,
		})
	}
	return out
}

func (a apiWithUnits) GetUnitsVariants(w http.ResponseWriter, r *http.Request, _ gen.GetUnitsVariantsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	rows, err := a.svc.List(r.Context(), biz)
	items := make([]gen.UnitsVariantSummary, 0, len(rows))
	for _, v := range rows {
		items = append(items, gen.UnitsVariantSummary{
			VariantId: v.VariantID, ProductId: v.ProductID, ProductName: v.ProductName, VariantName: v.VariantName, Sku: v.SKU,
			BasePrice: v.BasePrice, BaseUnit: v.BaseUnit, UnitsCount: int(v.UnitsCount), TiersCount: int(v.TiersCount),
		})
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithUnits) GetUnitsVariantsVariantId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetUnitsVariantsVariantIdParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	v, err := a.svc.Get(r.Context(), biz, id)
	a.reply(w, r, http.StatusOK, unitsVariantView(v), err)
}

func (a apiWithUnits) PutUnitsVariantsVariantId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutUnitsVariantsVariantIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.UnitsVariantInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	input := units.Input{BaseUnit: in.BaseUnit, BaseTiers: unitsTiersIn(in.BaseTiers)}
	for _, u := range in.Units {
		unit := units.Unit{
			ID: u.Id, Name: u.Name, FactorMilli: u.FactorMilli, Price: u.Price, Barcode: u.Barcode, Tiers: unitsTiersIn(u.Tiers),
		}
		if u.OutletPrices != nil {
			unit.OutletPrices = make([]units.OutletPrice, 0, len(*u.OutletPrices))
			for _, op := range *u.OutletPrices {
				unit.OutletPrices = append(unit.OutletPrices, units.OutletPrice{OutletID: op.OutletId, Price: op.Price})
			}
		}
		input.Units = append(input.Units, unit)
	}
	v, err := a.svc.Put(r.Context(), biz, id, input, by)
	a.reply(w, r, http.StatusOK, unitsVariantView(v), err)
}

func (a apiWithUnits) DeleteUnitsVariantsVariantId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.DeleteUnitsVariantsVariantIdParams) {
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
