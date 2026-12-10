package http

import (
	"net/http"

	devices "pos/api/internal/core/devices/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/httpx"
)

// apiWithOutlets serves GET /v1/outlets over the rest of the API (see apiWithAuth).
type apiWithOutlets struct {
	gen.ServerInterface
	svc devices.OutletService
}

func (a apiWithOutlets) GetOutlets(w http.ResponseWriter, r *http.Request, p gen.GetOutletsParams) {
	os, err := a.svc.ListOutlets(r.Context(), p.IncludeArchived != nil && *p.IncludeArchived)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.Outlet, 0, len(os))
	for _, o := range os {
		items = append(items, gen.Outlet{Id: o.ID, Name: o.Name, Code: o.Code, Address: o.Address, Phone: o.Phone, ArchivedAt: o.ArchivedAt})
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items})
}
