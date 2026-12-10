package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/sync/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// syncHandlers serves the device sync operations: push, pull and bootstrap. Business rules live in
// core/sync; this only decodes, calls it and encodes.
type syncHandlers struct {
	svc     api.Service
	metrics *syncMetrics // nil: no metrics
}

// apiWithSync puts the sync handlers over the rest of the API (see apiWithAuth).
type apiWithSync struct {
	gen.ServerInterface
	*syncHandlers
}

func (a apiWithSync) PostSyncPush(w http.ResponseWriter, r *http.Request) { a.push(w, r) }
func (a apiWithSync) GetSyncPull(w http.ResponseWriter, r *http.Request, p gen.GetSyncPullParams) {
	a.pull(w, r, p)
}
func (a apiWithSync) GetSyncBootstrap(w http.ResponseWriter, r *http.Request, p gen.GetSyncBootstrapParams) {
	a.bootstrap(w, r, p)
}

// device is the caller as the sync domain sees it. Sync is device-only (routepolicy.go), so a
// missing device principal means a wiring mistake and is refused.
func device(w http.ResponseWriter, r *http.Request) (api.Device, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindDevice {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return api.Device{}, false
	}
	return api.Device{BusinessID: p.BusinessID, OutletID: p.OutletID, ID: p.DeviceID, Role: p.DeviceRole, Revoked: p.DeviceRevoked}, true
}

type pushRequest struct {
	Mutations []api.Mutation `json:"mutations"`
}

type pushResult struct {
	MutationID uuid.UUID
	Result     api.Outcome
	Code       string
	Message    string
	Answer     map[string]any // extra fields of the mutation (shift.close), shown next to the others
}

// MarshalJSON writes the answer's fields flat in the result; the fixed fields win over a clash.
func (r pushResult) MarshalJSON() ([]byte, error) {
	m := make(map[string]any, len(r.Answer)+4)
	for k, v := range r.Answer {
		m[k] = v
	}
	m["mutation_id"], m["result"] = r.MutationID, r.Result
	if r.Code != "" {
		m["code"] = r.Code
	}
	if r.Message != "" {
		m["message"] = r.Message
	}
	return json.Marshal(m)
}

func (h *syncHandlers) push(w http.ResponseWriter, r *http.Request) {
	d, ok := device(w, r)
	if !ok {
		return
	}
	var in pushRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if len(in.Mutations) > api.MaxBatch {
		httpx.WriteProblem(w, r, apperr.New(apperr.KindUnprocessable, "batch_too_large", "Terlalu banyak mutasi dalam satu permintaan"))
		return
	}
	for i := range in.Mutations {
		// "payload": null and a missing payload are both an empty object, never nil bytes.
		if p := bytes.TrimSpace(in.Mutations[i].Payload); len(p) == 0 || bytes.Equal(p, []byte("null")) {
			in.Mutations[i].Payload = json.RawMessage(`{}`)
		}
	}
	results, now, err := h.svc.Push(r.Context(), d, in.Mutations)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	h.metrics.observe(in.Mutations, results, now)
	out := struct {
		ServerTime time.Time    `json:"server_time"`
		Results    []pushResult `json:"results"`
	}{ServerTime: now, Results: make([]pushResult, 0, len(results))}
	for _, res := range results {
		out.Results = append(out.Results, pushResult{MutationID: res.MutationID, Result: res.Outcome, Code: res.Code, Message: res.Message, Answer: res.Answer})
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (h *syncHandlers) pull(w http.ResponseWriter, r *http.Request, p gen.GetSyncPullParams) {
	d, ok := device(w, r)
	if !ok {
		return
	}
	limit := api.MaxPull
	if p.Limit != nil {
		limit = *p.Limit
	}
	page, err := h.svc.Pull(r.Context(), d, p.Cursor, limit)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{
		"changes": changesJSON(page.Changes), "cursor": page.Cursor, "has_more": page.HasMore, "server_time": page.ServerTime,
	})
}

// change is the wire form of api.Change. The data is passed on as the bytes the domain produced, so
// ids and amounts keep their exact digits.
type change struct {
	Seq      int64           `json:"seq,omitempty"`
	Entity   string          `json:"entity"`
	EntityID uuid.UUID       `json:"entity_id"`
	Op       string          `json:"op"`
	Data     json.RawMessage `json:"data,omitempty"`
}

func changesJSON(in []api.Change) []change {
	out := make([]change, 0, len(in))
	for _, c := range in {
		out = append(out, change{Seq: c.Seq, Entity: c.Entity, EntityID: c.EntityID, Op: c.Op, Data: c.Data})
	}
	return out
}

func (h *syncHandlers) bootstrap(w http.ResponseWriter, r *http.Request, p gen.GetSyncBootstrapParams) {
	d, ok := device(w, r)
	if !ok {
		return
	}
	token := ""
	if p.PageToken != nil {
		token = *p.PageToken
	}
	page, err := h.svc.Bootstrap(r.Context(), d, token)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var next *string // null on the last page
	if page.NextToken != "" {
		next = &page.NextToken
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, r, http.StatusOK, map[string]any{
		"entities": changesJSON(page.Entities), "next_page_token": next, "cursor": page.Cursor, "server_time": page.ServerTime,
	})
}
