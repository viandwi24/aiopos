package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	kitchen "pos/api/internal/modules/kitchen/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// kitchenHandlers serves /v1/fnb/kitchen/* of the module fnb.kitchen (MOD-02). Who may call is the
// route policy's; the module-on check and every rule are the service's.
type kitchenHandlers struct {
	svc kitchen.Service
}

// apiWithKitchen puts the kitchen handlers over the rest of the API (see apiWithAuth).
type apiWithKitchen struct {
	gen.ServerInterface
	*kitchenHandlers
}

func toGenStation(s kitchen.Station) gen.KitchenStation {
	ids := make([]openapi_types.UUID, 0, len(s.CategoryIDs))
	for _, id := range s.CategoryIDs {
		ids = append(ids, id)
	}
	return gen.KitchenStation{
		Id: s.ID, Name: s.Name, PrinterName: s.PrinterName, AutoPrint: s.AutoPrint,
		LateAfterMin: s.LateAfterMin, IsDefault: s.IsDefault, CategoryIds: ids,
	}
}

func uuids(in *[]openapi_types.UUID) *[]uuid.UUID {
	if in == nil {
		return nil
	}
	out := make([]uuid.UUID, 0, len(*in))
	for _, id := range *in {
		out = append(out, id)
	}
	return &out
}

func (a apiWithKitchen) GetFnbKitchenStations(w http.ResponseWriter, r *http.Request, _ gen.GetFnbKitchenStationsParams) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	list, err := a.svc.Stations(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.KitchenStation, 0, len(list))
	for _, s := range list {
		items = append(items, toGenStation(s))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (a apiWithKitchen) PostFnbKitchenStations(w http.ResponseWriter, r *http.Request, _ gen.PostFnbKitchenStationsParams) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	var in gen.PostFnbKitchenStationsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	st, err := a.svc.CreateStation(r.Context(), p.BusinessID, kitchen.StationInput{
		ID: in.Id, Name: &in.Name, PrinterName: in.PrinterName, AutoPrint: in.AutoPrint, LateAfterMin: in.LateAfterMin,
		CategoryIDs: uuids(in.CategoryIds),
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusCreated, toGenStation(st))
}

func (a apiWithKitchen) PatchFnbKitchenStationsStationId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchFnbKitchenStationsStationIdParams) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	var in gen.PatchFnbKitchenStationsStationIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	st, err := a.svc.UpdateStation(r.Context(), p.BusinessID, id, kitchen.StationInput{
		Name: in.Name, PrinterName: in.PrinterName, AutoPrint: in.AutoPrint, LateAfterMin: in.LateAfterMin,
		CategoryIDs: uuids(in.CategoryIds), Archived: in.Archived,
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toGenStation(st))
}

func (a apiWithKitchen) GetFnbKitchenSummary(w http.ResponseWriter, r *http.Request, q gen.GetFnbKitchenSummaryParams) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	date := ""
	if q.Date != nil {
		date = q.Date.Format("2006-01-02")
	}
	var asked *uuid.UUID
	if q.OutletId != nil {
		id := uuid.UUID(*q.OutletId)
		asked = &id
	}
	outlets, err := p.Scope.Filter(asked)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.Summary(r.Context(), p.BusinessID, date, outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	day, _ := parseDate(s.Date)
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, gen.KitchenSummary{
		Date: day, Timezone: s.Timezone, Tickets: s.Tickets, Waiting: s.Waiting,
		AvgWaitSeconds: s.AvgWaitSec, MaxWaitSeconds: s.MaxWaitSec,
	})
}
