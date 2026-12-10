package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	devices "pos/api/internal/core/devices/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
)

// devicesHandlers serves pairing codes, pairing, the device list and revoke.
type devicesHandlers struct {
	svc devices.Service
	// proxyHops tells httpx.ClientIP how many proxies in front of us to skip.
	proxyHops int
	// clientIPHeader is the edge proxy header that holds the caller address, or empty.
	clientIPHeader string
}

// apiWithDevices puts the devices handlers over the rest of the API (see apiWithAuth).
type apiWithDevices struct {
	gen.ServerInterface
	*devicesHandlers
}

func (a apiWithDevices) GetDevices(w http.ResponseWriter, r *http.Request, p gen.GetDevicesParams) {
	a.list(w, r, p)
}
func (a apiWithDevices) PostDevicesPairingCodes(w http.ResponseWriter, r *http.Request, _ gen.PostDevicesPairingCodesParams) {
	a.createCode(w, r)
}
func (a apiWithDevices) PostDevicesPair(w http.ResponseWriter, r *http.Request) { a.pair(w, r) }
func (a apiWithDevices) PostDevicesEnroll(w http.ResponseWriter, r *http.Request, _ gen.PostDevicesEnrollParams) {
	a.enroll(w, r)
}
func (a apiWithDevices) PostDevicesDeviceIdRevoke(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostDevicesDeviceIdRevokeParams) {
	a.revoke(w, r, id)
}

func (a apiWithDevices) GetDevicesDeviceIdHeldMutations(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, p gen.GetDevicesDeviceIdHeldMutationsParams) {
	a.listHeld(w, r, id, p)
}
func (a apiWithDevices) PostDevicesDeviceIdHeldMutationsResolve(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostDevicesDeviceIdHeldMutationsResolveParams) {
	a.resolve(w, r, id)
}

func (h *devicesHandlers) createCode(w http.ResponseWriter, r *http.Request) {
	var in gen.PostDevicesPairingCodesJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	role := ""
	if in.Role != nil {
		role = string(*in.Role)
	}
	c, err := h.svc.CreatePairingCode(r.Context(), in.OutletId, role, deref(in.ExitPin))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w) // a code in a cache is a code anyone could use
	httpx.WriteJSON(w, r, http.StatusCreated, map[string]any{"code": c.Code, "expires_at": c.ExpiresAt})
}

func (h *devicesHandlers) pair(w http.ResponseWriter, r *http.Request) {
	var in gen.PostDevicesPairJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	res, err := h.svc.Pair(r.Context(), httpx.ClientIP(r, h.clientIPHeader, h.proxyHops), devices.PairInput{
		Code: in.Code, Platform: string(in.Platform), Name: in.Name, AppVersion: deref(in.AppVersion)})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w) // carries the device token, which is shown once
	httpx.WriteJSON(w, r, http.StatusCreated, gen.PairResult{
		DeviceId: &res.DeviceID, DeviceCode: &res.DeviceCode, DeviceToken: &res.Token,
		BusinessId: &res.BusinessID, OutletId: &res.OutletID, OutletCode: &res.OutletCode, CashDrawerId: drawerOf(res),
		Role: pairRole(res), ExitPinHash: nilIfEmpty(res.ExitPinHash)})
}

func (h *devicesHandlers) enroll(w http.ResponseWriter, r *http.Request) {
	var in gen.PostDevicesEnrollJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	res, err := h.svc.Enroll(r.Context(), devices.EnrollInput{
		OutletID: in.OutletId, Platform: string(in.Platform), Name: in.Name, AppVersion: deref(in.AppVersion)})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w) // carries the device token, which is shown once; also keeps it out of idempotency storage
	httpx.WriteJSON(w, r, http.StatusCreated, gen.PairResult{
		DeviceId: &res.DeviceID, DeviceCode: &res.DeviceCode, DeviceToken: &res.Token,
		BusinessId: &res.BusinessID, OutletId: &res.OutletID, OutletCode: &res.OutletCode, CashDrawerId: drawerOf(res),
		Role: pairRole(res)})
}

func (h *devicesHandlers) list(w http.ResponseWriter, r *http.Request, p gen.GetDevicesParams) {
	var outlet *uuid.UUID
	if p.OutletId != nil {
		id := uuid.UUID(*p.OutletId)
		outlet = &id
	}
	ds, err := h.svc.List(r.Context(), outlet)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.Device, 0, len(ds))
	for _, d := range ds {
		status := gen.DeviceStatus("active")
		if d.Revoked() {
			status = "revoked"
		}
		items = append(items, gen.Device{
			Id: d.ID, OutletId: d.OutletID, Code: d.Code, Name: d.Name,
			Role: gen.DeviceRole(d.Role), Platform: gen.DevicePlatform(d.Platform),
			AppVersion: d.AppVersion, PairedAt: d.PairedAt, LastSeenAt: d.LastSeenAt,
			LastPushAt: d.LastPushAt, LastPullAt: d.LastPullAt, Idle: d.Idle, ReplacedByDeviceId: d.ReplacedBy,
			PendingMutations: d.PendingMutations, HeldMutations: d.HeldMutations, Status: status, RevokedAt: d.RevokedAt})
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items, "idle_after_days": int(h.svc.IdleAfter().Hours() / 24)})
}

func (h *devicesHandlers) revoke(w http.ResponseWriter, r *http.Request, id openapi_types.UUID) {
	// The body is optional: a plain revoke has none.
	var in gen.PostDevicesDeviceIdRevokeJSONBody
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, err)
			return
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Isi permintaan harus berupa JSON yang valid."))
		return
	}
	if err := h.svc.Revoke(r.Context(), id, in.RejectHeld != nil && *in.RejectHeld); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *devicesHandlers) listHeld(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, p gen.GetDevicesDeviceIdHeldMutationsParams) {
	limit := 0
	if p.Limit != nil {
		limit = *p.Limit
	}
	page, err := h.svc.ListHeld(r.Context(), id, p.Cursor, limit)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.HeldMutation, 0, len(page.Items))
	for _, m := range page.Items {
		var payload map[string]any
		if err := json.Unmarshal(m.Payload, &payload); err != nil {
			payload = map[string]any{}
		}
		items = append(items, gen.HeldMutation{MutationId: m.MutationID, DeviceSeq: m.DeviceSeq, Type: m.Type,
			CreatedAt: m.CreatedAt, ReceivedAt: m.ReceivedAt, ActorId: m.ActorID, Payload: payload})
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": page.NextCursor})
}

func (h *devicesHandlers) resolve(w http.ResponseWriter, r *http.Request, id openapi_types.UUID) {
	var in gen.PostDevicesDeviceIdHeldMutationsResolveJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var accept bool
	switch in.Decision {
	case gen.Accept:
		accept = true
	case gen.Reject:
	default:
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithDetail("decision harus accept atau reject."))
		return
	}
	var ids []uuid.UUID
	if in.MutationIds != nil {
		if len(*in.MutationIds) > 200 {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithDetail("Paling banyak 200 mutasi sekali putus."))
			return
		}
		for _, m := range *in.MutationIds {
			ids = append(ids, uuid.UUID(m))
		}
	}
	res, err := h.svc.Resolve(r.Context(), id, accept, ids)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := make([]pushResult, 0, len(res.Results))
	for _, x := range res.Results {
		out = append(out, pushResult{MutationID: x.MutationID, Result: x.Outcome, Code: x.Code, Message: x.Message})
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{"results": out, "remaining": res.Remaining})
}

// drawerOf is the cash drawer of a paired device; nil for a role without a till (a display, a kiosk).
func drawerOf(res devices.Paired) *uuid.UUID {
	if res.CashDrawerID == uuid.Nil {
		return nil
	}
	return &res.CashDrawerID
}

func pairRole(res devices.Paired) *gen.PairResultRole {
	r := gen.PairResultRole(res.Role)
	return &r
}
