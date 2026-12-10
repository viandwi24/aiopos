package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// dataHandlers serves the audit log viewer (CORE-35), full data export (CORE-36) and temporary
// support access (US-152). Who may call is the route policy table's (audit.view, data.export,
// settings.manage); the rules are the platform domain's.
type dataHandlers struct {
	audit   platform.AuditLog
	exports platform.Exports
	support platform.SupportAccess
}

// apiWithData puts the data handlers over the rest of the API (see apiWithAuth).
type apiWithData struct {
	gen.ServerInterface
	*dataHandlers
}

func actorOf(p auth.Principal) platform.Actor {
	return platform.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil},
	}
}

func userPrincipal(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return auth.Principal{}, false
	}
	return p, true
}

func (a apiWithData) GetAuditLog(w http.ResponseWriter, r *http.Request, params gen.GetAuditLogParams) {
	p, ok := userPrincipal(w, r)
	if !ok {
		return
	}
	f := platform.AuditFilter{ActorID: params.ActorId, OutletID: params.OutletId}
	if params.From != nil {
		t := params.From.Time
		f.From = &t
	}
	if params.To != nil {
		t := params.To.Time
		f.To = &t
	}
	if params.Action != nil {
		f.Action = *params.Action
	}
	if params.TargetType != nil {
		f.TargetType = *params.TargetType
	}
	if params.Cursor != nil {
		f.Cursor = *params.Cursor
	}
	if params.Limit != nil {
		f.Limit = *params.Limit
	}
	outlets, err := p.Scope.Filter(params.OutletId)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if params.OutletId == nil {
		f.Outlets = outlets // nil for an unrestricted member: business-wide entries are shown too
	}
	items, next, err := a.audit.Search(r.Context(), p.BusinessID, f)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := make([]gen.AuditEntry, 0, len(items))
	for _, e := range items {
		data := map[string]any{}
		_ = json.Unmarshal(e.Data, &data)
		out = append(out, gen.AuditEntry{
			Id: strconv.FormatInt(e.ID, 10), Action: e.Action, TargetType: strOrNil(e.TargetType),
			TargetId: nullID(e.TargetID), ActorId: nullID(e.ActorID), ActorName: strOrNil(e.ActorName),
			ApproverId: nullID(e.ApproverID), ApproverName: strOrNil(e.ApproverName),
			DeviceId: nullID(e.DeviceID), DeviceName: strOrNil(e.DeviceName),
			OutletId: nullID(e.OutletID), OutletName: strOrNil(e.OutletName),
			Data: data, CreatedAt: e.CreatedAt,
		})
	}
	resp := struct {
		Items      []gen.AuditEntry `json:"items"`
		NextCursor *string          `json:"next_cursor"`
	}{Items: out, NextCursor: strOrNil(next)}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, resp)
}

func (a apiWithData) GetExports(w http.ResponseWriter, r *http.Request, _ gen.GetExportsParams) {
	p, ok := userPrincipal(w, r)
	if !ok {
		return
	}
	list, err := a.exports.List(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.DataExport, 0, len(list))
	for _, e := range list {
		items = append(items, toGenExport(e))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, struct {
		Items []gen.DataExport `json:"items"`
	}{items})
}

func (a apiWithData) PostExports(w http.ResponseWriter, r *http.Request, _ gen.PostExportsParams) {
	p, ok := userPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PostExportsJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if in.Id == uuid.Nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("id", "required", "Wajib diisi"))
		return
	}
	e, err := a.exports.Request(r.Context(), p.BusinessID, in.Id, actorOf(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusAccepted, toGenExport(e))
}

func (a apiWithData) GetExportsExportId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetExportsExportIdParams) {
	p, ok := userPrincipal(w, r)
	if !ok {
		return
	}
	e, err := a.exports.Get(r.Context(), p.BusinessID, id)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenExport(e))
}

func (a apiWithData) GetExportsExportIdDownload(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetExportsExportIdDownloadParams) {
	p, ok := userPrincipal(w, r)
	if !ok {
		return
	}
	f, err := a.exports.Download(r.Context(), p.BusinessID, id, actorOf(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.Name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Content)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.Content)
}

func (a apiWithData) GetSupportAccess(w http.ResponseWriter, r *http.Request, _ gen.GetSupportAccessParams) {
	p, ok := userPrincipal(w, r)
	if !ok {
		return
	}
	list, err := a.support.List(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.SupportAccessGrant, 0, len(list))
	for _, g := range list {
		items = append(items, toGenGrant(g))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, struct {
		Items []gen.SupportAccessGrant `json:"items"`
	}{items})
}

func (a apiWithData) PostSupportAccess(w http.ResponseWriter, r *http.Request, _ gen.PostSupportAccessParams) {
	p, ok := userPrincipal(w, r)
	if !ok {
		return
	}
	var in gen.PostSupportAccessJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if in.Id == uuid.Nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("id", "required", "Wajib diisi"))
		return
	}
	note := ""
	if in.Note != nil {
		note = *in.Note
	}
	g, err := a.support.Grant(r.Context(), p.BusinessID, in.Id, in.Hours, note, actorOf(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	g.GrantedByName = "" // the list carries names; the caller is the granter
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusCreated, toGenGrant(g))
}

func (a apiWithData) PostSupportAccessGrantIdRevoke(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostSupportAccessGrantIdRevokeParams) {
	p, ok := userPrincipal(w, r)
	if !ok {
		return
	}
	g, err := a.support.Revoke(r.Context(), p.BusinessID, id, actorOf(p))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenGrant(g))
}

func toGenExport(e platform.DataExport) gen.DataExport {
	counts := e.RowCounts
	if counts == nil {
		counts = map[string]int{}
	}
	return gen.DataExport{
		Id: e.ID, Status: gen.DataExportStatus(e.Status), FileName: strOrNil(e.FileName), FileSize: e.FileSize,
		RowCounts: counts, Error: strOrNil(e.Error), CreatedAt: e.CreatedAt, FinishedAt: e.FinishedAt, ExpiresAt: e.ExpiresAt,
	}
}

func toGenGrant(g platform.SupportGrant) gen.SupportAccessGrant {
	return gen.SupportAccessGrant{
		Id: g.ID, Status: gen.SupportAccessGrantStatus(g.Status), Access: gen.SupportAccessGrantAccess(g.Access),
		Note: strOrNil(g.Note), StartsAt: g.StartsAt, ExpiresAt: g.ExpiresAt, RevokedAt: utcPtr(g.RevokedAt),
		GrantedByName: strOrNil(g.GrantedByName), RevokedByName: strOrNil(g.RevokedByName), CreatedAt: g.CreatedAt,
	}
}

func strOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nullID(id uuid.NullUUID) *openapi_types.UUID {
	if !id.Valid {
		return nil
	}
	v := id.UUID
	return &v
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
