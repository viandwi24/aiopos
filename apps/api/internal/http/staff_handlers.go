package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	staff "pos/api/internal/core/staff/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// staffHandlers serves the staff operations. Handlers only decode, call the staff service and
// encode; who may call is decided by the route policy table. A PIN is read from the body, passed on
// and never written back: no response, log or error carries it.
type staffHandlers struct {
	svc staff.Service
}

// apiWithStaff puts the staff handlers over the rest of the API (see apiWithAuth).
type apiWithStaff struct {
	gen.ServerInterface
	*staffHandlers
}

func (a apiWithStaff) GetStaff(w http.ResponseWriter, r *http.Request, _ gen.GetStaffParams) {
	a.list(w, r)
}
func (a apiWithStaff) PostStaff(w http.ResponseWriter, r *http.Request, _ gen.PostStaffParams) {
	a.create(w, r)
}
func (a apiWithStaff) PatchStaffStaffId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchStaffStaffIdParams) {
	a.update(w, r, id)
}

func toGenStaff(s staff.Staff) gen.Staff {
	role, status := gen.StaffRole(s.Role), gen.StaffStatus(s.Status)
	outlets := s.OutletIDs
	if outlets == nil {
		outlets = []uuid.UUID{}
	}
	limit := int(s.DiscountLimitBP)
	return gen.Staff{
		Id: &s.ID, DisplayName: &s.DisplayName, Role: &role, Status: &status, HasLogin: &s.HasLogin, HasPin: &s.HasPIN,
		AllOutlets: &s.AllOutlets, OutletIds: &outlets, PermissionsAdd: &s.PermissionsAdd, PermissionsRemove: &s.PermissionsRemove,
		DiscountLimitBp: &limit,
	}
}

func (h *staffHandlers) list(w http.ResponseWriter, r *http.Request) {
	all, err := h.svc.List(r.Context())
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.Staff, 0, len(all))
	for _, s := range all {
		items = append(items, toGenStaff(s))
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (h *staffHandlers) create(w http.ResponseWriter, r *http.Request) {
	var in gen.CreateStaffRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	create := staff.CreateStaff{
		ID: in.Id, DisplayName: in.DisplayName, Role: auth.Role(in.Role), PIN: deref(in.Pin),
		AllOutlets: in.AllOutlets == nil || *in.AllOutlets, OutletIDs: deref(in.OutletIds),
		PermissionsAdd: deref(in.PermissionsAdd), PermissionsRemove: deref(in.PermissionsRemove),
	}
	if in.DiscountLimitBp != nil {
		if *in.DiscountLimitBp < 0 || *in.DiscountLimitBp > staff.MaxDiscountLimitBP {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithDetail("Batas diskon 0 sampai %d basis poin.", staff.MaxDiscountLimitBP))
			return
		}
		limit := int32(*in.DiscountLimitBp)
		create.DiscountLimitBP = &limit
	}
	s, err := h.svc.Create(r.Context(), create)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusCreated, toGenStaff(s))
}

func (h *staffHandlers) update(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var in gen.UpdateStaffRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	up := staff.UpdateStaff{
		DisplayName: in.DisplayName, PIN: in.Pin, AllOutlets: in.AllOutlets, OutletIDs: in.OutletIds,
		PermissionsAdd: in.PermissionsAdd, PermissionsRemove: in.PermissionsRemove,
	}
	if in.Role != nil {
		role := auth.Role(*in.Role)
		up.Role = &role
	}
	if in.Status != nil {
		st := string(*in.Status)
		up.Status = &st
	}
	if in.DiscountLimitBp != nil {
		if *in.DiscountLimitBp < 0 || *in.DiscountLimitBp > staff.MaxDiscountLimitBP {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithDetail("Batas diskon 0 sampai %d basis poin.", staff.MaxDiscountLimitBP))
			return
		}
		limit := int32(*in.DiscountLimitBp)
		up.DiscountLimitBP = &limit
	}
	s, err := h.svc.Update(r.Context(), id, up)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toGenStaff(s))
}
