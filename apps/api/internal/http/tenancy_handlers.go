package http

import (
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	tenancy "pos/api/internal/core/tenancy/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// apiWithTenancy serves the businesses of an account, the preset and extra outlets over the rest of
// the API (see apiWithAuth).
type apiWithTenancy struct {
	gen.ServerInterface
	svc tenancy.Service
}

func businessBody(b tenancy.Business) gen.BusinessSummary {
	out := gen.BusinessSummary{
		Id: b.ID, Name: b.Name, BusinessType: gen.BusinessSummaryBusinessType(b.BusinessType),
		Role: gen.BusinessSummaryRole(b.Role), Plan: gen.BusinessSummaryPlan(b.Plan),
		Preset: gen.Preset(b.Preset), Timezone: b.Timezone}
	if b.Outlet != nil {
		o := outletBody(*b.Outlet)
		out.Outlet = &o
	}
	return out
}

func outletBody(o tenancy.Outlet) gen.Outlet {
	return gen.Outlet{Id: o.ID, Name: o.Name, Code: o.Code, Address: o.Address, Phone: o.Phone, ArchivedAt: o.ArchivedAt}
}

func (a apiWithTenancy) GetBusinesses(w http.ResponseWriter, r *http.Request) {
	bs, err := a.svc.ListBusinesses(r.Context())
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.BusinessSummary, 0, len(bs))
	for _, b := range bs {
		items = append(items, businessBody(b))
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (a apiWithTenancy) PostBusinesses(w http.ResponseWriter, r *http.Request, _ gen.PostBusinessesParams) {
	var in gen.CreateBusinessRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var first tenancy.OutletInput // every field optional: the service fills what is missing
	if o := in.Outlet; o != nil {
		first = tenancy.OutletInput{ID: derefUUID(o.Id), Name: deref(o.Name), Code: deref(o.Code)}
	}
	b, err := a.svc.CreateBusiness(r.Context(), tenancy.CreateBusinessInput{
		ID: in.Id, Name: in.Name, BusinessType: string(in.BusinessType), Timezone: deref(in.Timezone), Outlet: first})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusCreated, businessBody(b))
}

func (a apiWithTenancy) PutSettingsPreset(w http.ResponseWriter, r *http.Request, _ gen.PutSettingsPresetParams) {
	var in gen.PutSettingsPresetJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	p := tenancy.Preset(in.Preset)
	if !p.Valid() {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithDetail("preset harus fnb, retail, service, atau other."))
		return
	}
	got, err := a.svc.SetPreset(r.Context(), p)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"preset": got})
}

func (a apiWithTenancy) PostOutlets(w http.ResponseWriter, r *http.Request, _ gen.PostOutletsParams) {
	var in gen.PostOutletsJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	o, err := a.svc.CreateOutlet(r.Context(), tenancy.OutletInput{
		ID: in.Id, Name: in.Name, Code: in.Code, Address: deref(in.Address), Phone: deref(in.Phone)})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusCreated, outletBody(o))
}

func (a apiWithTenancy) PatchSettingsBusiness(w http.ResponseWriter, r *http.Request, _ gen.PatchSettingsBusinessParams) {
	var in gen.PatchSettingsBusinessJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	b, err := a.svc.UpdateBusiness(r.Context(), tenancy.BusinessPatch{Name: in.Name, Timezone: in.Timezone})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, businessBody(b))
}

func (a apiWithTenancy) PatchOutletsOutletId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchOutletsOutletIdParams) {
	var in gen.UpdateOutletRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	o, err := a.svc.UpdateOutlet(r.Context(), id, tenancy.OutletPatch{Name: in.Name, Address: in.Address, Phone: in.Phone})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, outletBody(o))
}

func (a apiWithTenancy) PostOutletsOutletIdArchive(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostOutletsOutletIdArchiveParams) {
	o, err := a.svc.ArchiveOutlet(r.Context(), id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, outletBody(o))
}

func (a apiWithTenancy) PostOutletsOutletIdRestore(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostOutletsOutletIdRestoreParams) {
	o, err := a.svc.RestoreOutlet(r.Context(), id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, outletBody(o))
}
