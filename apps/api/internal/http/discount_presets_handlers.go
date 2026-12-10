package http

import (
	"net/http"

	"github.com/google/uuid"

	sales "pos/api/internal/core/sales/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// discountPresetsHandlers serves the admin list of ready-made discounts (PAR-02). Who may call is the route
// policy's (discount.manage); validation, change_log and audit are the service's.
type discountPresetsHandlers struct {
	svc sales.Presets
}

// apiWithDiscountPresets puts the ready-made discount handlers over the rest of the API (see apiWithAuth).
type apiWithDiscountPresets struct {
	gen.ServerInterface
	*discountPresetsHandlers
}

func (a apiWithDiscountPresets) GetDiscountPresets(w http.ResponseWriter, r *http.Request, _ gen.GetDiscountPresetsParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	list, err := a.svc.List(r.Context(), p.BusinessID)
	a.writeList(w, r, list, err)
}

func (a apiWithDiscountPresets) PostDiscountPresets(w http.ResponseWriter, r *http.Request, _ gen.PostDiscountPresetsParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	var in gen.PostDiscountPresetsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	input := sales.PresetInput{Name: in.Name, Kind: string(in.Kind), Value: in.Value}
	if in.Scope != nil {
		input.Scope = string(*in.Scope)
	}
	m, err := a.svc.Create(r.Context(), p.BusinessID, input, presetActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, toGenPreset(m))
}

func (a apiWithDiscountPresets) PutDiscountPresetsOrder(w http.ResponseWriter, r *http.Request, _ gen.PutDiscountPresetsOrderParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	var in gen.PutDiscountPresetsOrderJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	ids := make([]uuid.UUID, 0, len(in.Ids))
	for _, id := range in.Ids {
		ids = append(ids, uuid.UUID(id))
	}
	list, err := a.svc.Reorder(r.Context(), p.BusinessID, ids, presetActor(p))
	a.writeList(w, r, list, err)
}

func (a apiWithDiscountPresets) PatchDiscountPresetsPresetId(w http.ResponseWriter, r *http.Request, id uuid.UUID, _ gen.PatchDiscountPresetsPresetIdParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	var in gen.PatchDiscountPresetsPresetIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	patch := sales.PresetPatch{Name: in.Name, Value: in.Value, Enabled: in.Enabled}
	if in.Kind != nil {
		k := string(*in.Kind)
		patch.Kind = &k
	}
	if in.Scope != nil {
		s := string(*in.Scope)
		patch.Scope = &s
	}
	m, err := a.svc.Update(r.Context(), p.BusinessID, id, patch, presetActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenPreset(m))
}

func (a apiWithDiscountPresets) PostDiscountPresetsPresetIdArchive(w http.ResponseWriter, r *http.Request, id uuid.UUID, _ gen.PostDiscountPresetsPresetIdArchiveParams) {
	p, ok := a.principal(w, r)
	if !ok {
		return
	}
	m, err := a.svc.Archive(r.Context(), p.BusinessID, id, presetActor(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenPreset(m))
}

func (h *discountPresetsHandlers) principal(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return auth.Principal{}, false
	}
	return p, true
}

func (h *discountPresetsHandlers) writeList(w http.ResponseWriter, r *http.Request, list []sales.Preset, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.DiscountPreset, 0, len(list))
	for _, m := range list {
		items = append(items, toGenPreset(m))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func presetActor(p auth.Principal) sales.PresetActor {
	return sales.PresetActor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil},
	}
}

func toGenPreset(m sales.Preset) gen.DiscountPreset {
	return gen.DiscountPreset{
		Id: m.ID, Name: m.Name, Kind: gen.DiscountPresetKind(m.Kind), Value: m.Value,
		Scope: gen.DiscountPresetScope(m.Scope), Enabled: m.Enabled, Sort: int(m.Sort),
	}
}
