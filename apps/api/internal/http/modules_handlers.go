package http

import (
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/http/gen"
	tally "pos/api/internal/modules/dailytally/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// modulesHandlers serves the module switches (module-system.md section 4) and the one module
// read path that exists, the daily tally (issue #42).
type modulesHandlers struct {
	modules platform.Modules
	tally   tally.Service
}

// apiWithModules puts the module handlers over the rest of the API (see apiWithAuth).
type apiWithModules struct {
	gen.ServerInterface
	*modulesHandlers
}

func (a apiWithModules) GetModules(w http.ResponseWriter, r *http.Request, _ gen.GetModulesParams) {
	a.list(w, r)
}
func (a apiWithModules) PostModulesModuleKeyEnable(w http.ResponseWriter, r *http.Request, key string, _ gen.PostModulesModuleKeyEnableParams) {
	a.switchModule(w, r, key, true)
}
func (a apiWithModules) PostModulesModuleKeyDisable(w http.ResponseWriter, r *http.Request, key string, _ gen.PostModulesModuleKeyDisableParams) {
	a.switchModule(w, r, key, false)
}
func (a apiWithModules) GetInsightsDailyTally(w http.ResponseWriter, r *http.Request, p gen.GetInsightsDailyTallyParams) {
	a.dailyTally(w, r, p)
}

func (h *modulesHandlers) list(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	ms, err := h.modules.List(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.Module, 0, len(ms))
	for _, m := range ms {
		items = append(items, moduleView(m))
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func (h *modulesHandlers) switchModule(w http.ResponseWriter, r *http.Request, key string, on bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	by := platform.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: true},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: true},
	}
	var (
		m   platform.BusinessModule
		err error
	)
	if on {
		m, err = h.modules.Enable(r.Context(), p.BusinessID, key, by)
	} else {
		m, err = h.modules.Disable(r.Context(), p.BusinessID, key, by)
	}
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, moduleView(m))
}

func (h *modulesHandlers) dailyTally(w http.ResponseWriter, r *http.Request, p gen.GetInsightsDailyTallyParams) {
	pr, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	date := ""
	if p.Date != nil {
		date = p.Date.Format("2006-01-02")
	}
	var outlet *uuid.UUID
	if p.OutletId != nil {
		id := uuid.UUID(*p.OutletId)
		outlet = &id
	}
	// The outlets the caller may see: all of them for an owner, their own for a limited member. A
	// requested outlet outside the scope is refused here, besides in the auth middleware.
	outlets, err := pr.Scope.Filter(outlet)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	d, err := h.tally.Day(r.Context(), pr.BusinessID, date, outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	day, _ := parseDate(d.Date)
	out := gen.DailyTally{
		Date: day, Timezone: d.Timezone, GrossOnly: d.GrossOnly, CountingSince: d.CountSince,
		OrderCount: d.OrderCount, Revenue: d.Revenue, Hours: make([]gen.DailyTallyHour, 0, len(d.Hours)),
	}
	for _, h := range d.Hours {
		out.Hours = append(out.Hours, gen.DailyTallyHour{Hour: h.Hour, OrderCount: h.OrderCount, Revenue: h.Revenue})
	}
	noStore(w) // a figure of today must not come from a cache
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func moduleView(m platform.BusinessModule) gen.Module {
	dep := m.DependsOn
	if dep == nil {
		dep = []string{}
	}
	return gen.Module{
		DependsOn: &dep,
		Key:       m.Key, Name: m.Name, Status: gen.ModuleStatus(m.Status),
		TrialEndsAt: m.TrialEndsAt, PaidUntil: m.PaidUntil, EnabledAt: m.EnabledAt, DisabledAt: m.DisabledAt,
	}
}

func parseDate(s string) (openapi_types.Date, error) {
	var d openapi_types.Date
	err := d.UnmarshalText([]byte(s))
	return d, err
}
