package http

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	tables "pos/api/internal/modules/fnbtables/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// fnbTablesHandlers serves the floor plan of the module fnb.tables (MOD-01) to the admin. Who may
// call is the route policy's; the outlet scope and the module switch are the service's.
type fnbTablesHandlers struct {
	svc tables.Service
}

// apiWithFnbTables puts the table handlers over the rest of the API (see apiWithAuth).
type apiWithFnbTables struct {
	gen.ServerInterface
	*fnbTablesHandlers
}

type fnbAreaJSON struct {
	ID       uuid.UUID `json:"id"`
	OutletID uuid.UUID `json:"outlet_id"`
	Name     string    `json:"name"`
	Sort     int       `json:"sort"`
}

type fnbBillJSON struct {
	OrderID uuid.UUID `json:"order_id"`
	Role    string    `json:"role"`
}

type fnbTableJSON struct {
	ID       uuid.UUID     `json:"id"`
	OutletID uuid.UUID     `json:"outlet_id"`
	AreaID   *uuid.UUID    `json:"area_id"`
	AreaName *string       `json:"area_name"`
	Name     string        `json:"name"`
	Seats    *int          `json:"seats"`
	Sort     int           `json:"sort"`
	Status   string        `json:"status"`
	Bills    []fnbBillJSON `json:"bills"`
}

func toAreaJSON(a tables.Area) fnbAreaJSON {
	return fnbAreaJSON{ID: a.ID, OutletID: a.OutletID, Name: a.Name, Sort: a.Sort}
}

func toTableJSON(t tables.Table) fnbTableJSON {
	out := fnbTableJSON{
		ID: t.ID, OutletID: t.OutletID, AreaID: t.AreaID, AreaName: t.AreaName, Name: t.Name, Seats: t.Seats,
		Sort: t.Sort, Status: t.Status(), Bills: make([]fnbBillJSON, 0, len(t.Bills)),
	}
	for _, b := range t.Bills {
		out.Bills = append(out.Bills, fnbBillJSON{OrderID: b.OrderID, Role: b.Role})
	}
	return out
}

func (h *fnbTablesHandlers) caller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return auth.Principal{}, false
	}
	return p, true
}

func (a apiWithFnbTables) GetFnbFloor(w http.ResponseWriter, r *http.Request, params gen.GetFnbFloorParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var outlet *uuid.UUID
	if params.OutletId != nil {
		id := uuid.UUID(*params.OutletId)
		outlet = &id
	}
	outlets, err := p.Scope.Filter(outlet)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	areas, ts, err := a.svc.Floor(r.Context(), p.BusinessID, outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := struct {
		Areas  []fnbAreaJSON  `json:"areas"`
		Tables []fnbTableJSON `json:"tables"`
	}{Areas: make([]fnbAreaJSON, 0, len(areas)), Tables: make([]fnbTableJSON, 0, len(ts))}
	for _, x := range areas {
		out.Areas = append(out.Areas, toAreaJSON(x))
	}
	for _, x := range ts {
		out.Tables = append(out.Tables, toTableJSON(x))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithFnbTables) PostFnbAreas(w http.ResponseWriter, r *http.Request, _ gen.PostFnbAreasParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in gen.FnbAreaCreate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := p.Scope.Check(in.OutletId); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	area := tables.Area{ID: in.Id, OutletID: in.OutletId, Name: in.Name}
	if in.Sort != nil {
		area.Sort = *in.Sort
	}
	got, err := a.svc.CreateArea(r.Context(), p.BusinessID, area)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, toAreaJSON(got))
}

func (a apiWithFnbTables) PatchFnbAreasAreaId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchFnbAreasAreaIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in gen.FnbAreaPatch
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	got, err := a.svc.UpdateArea(r.Context(), p.BusinessID, p.Scope, id, in.Name, in.Sort)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toAreaJSON(got))
}

func (a apiWithFnbTables) PostFnbAreasAreaIdArchive(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostFnbAreasAreaIdArchiveParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	if err := a.svc.ArchiveArea(r.Context(), p.BusinessID, p.Scope, id); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a apiWithFnbTables) PostFnbTables(w http.ResponseWriter, r *http.Request, _ gen.PostFnbTablesParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in gen.FnbTablesCreate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if err := p.Scope.Check(in.OutletId); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]tables.NewTable, 0, len(in.Items))
	for _, it := range in.Items {
		n := tables.NewTable{ID: it.Id, Name: it.Name, Seats: it.Seats}
		if it.AreaId != nil {
			id := uuid.UUID(*it.AreaId)
			n.AreaID = &id
		}
		items = append(items, n)
	}
	got, err := a.svc.CreateTables(r.Context(), p.BusinessID, in.OutletId, items)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := make([]fnbTableJSON, 0, len(got))
	for _, t := range got {
		out = append(out, toTableJSON(t))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, map[string]any{"items": out})
}

func (a apiWithFnbTables) PatchFnbTablesTableId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchFnbTablesTableIdParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	// A key that is present with null means "clear it" (seats, area); an absent key means "keep".
	var raw map[string]json.RawMessage
	if err := decode(r, &raw); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var patch tables.TablePatch
	bad := func() { httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Isi permintaan tidak sesuai.")) }
	if v, ok := raw["name"]; ok {
		var s string
		if json.Unmarshal(v, &s) != nil {
			bad()
			return
		}
		patch.Name = &s
	}
	if v, ok := raw["sort"]; ok {
		var n int
		if json.Unmarshal(v, &n) != nil {
			bad()
			return
		}
		patch.Sort = &n
	}
	if v, ok := raw["seats"]; ok {
		patch.SetSeats = true
		if string(v) != "null" {
			var n int
			if json.Unmarshal(v, &n) != nil {
				bad()
				return
			}
			patch.Seats = &n
		}
	}
	if v, ok := raw["area_id"]; ok {
		patch.SetArea = true
		if string(v) != "null" {
			var u uuid.UUID
			if json.Unmarshal(v, &u) != nil {
				bad()
				return
			}
			patch.AreaID = &u
		}
	}
	got, err := a.svc.UpdateTable(r.Context(), p.BusinessID, p.Scope, id, patch)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toTableJSON(got))
}

func (a apiWithFnbTables) PostFnbTablesTableIdArchive(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostFnbTablesTableIdArchiveParams) {
	p, ok := a.caller(w, r)
	if !ok {
		return
	}
	if err := a.svc.ArchiveTable(r.Context(), p.BusinessID, p.Scope, id); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
