package http_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/sync/api"
	apihttp "pos/api/internal/http"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/auth"
)

// fakeSync records what the handlers pass down and answers with fixed data.
type fakeSync struct {
	dev     api.Device
	pushed  []api.Mutation
	cursor  int64
	limit   int
	token   string
	results []api.Outcome
	answers []map[string]any // answer of the mutation at the same index, if any
}

func (f *fakeSync) Push(_ context.Context, d api.Device, ms []api.Mutation) ([]api.Result, time.Time, error) {
	f.dev, f.pushed = d, ms
	out := make([]api.Result, len(ms))
	for i, m := range ms {
		out[i] = api.Result{MutationID: m.ID, Outcome: api.Applied}
		if i < len(f.results) {
			out[i].Outcome = f.results[i]
		}
		if i < len(f.answers) {
			out[i].Answer = f.answers[i]
		}
	}
	return out, time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC), nil
}

func (f *fakeSync) ListHeld(context.Context, api.Device, *uuid.UUID, int) (api.HeldPage, error) {
	return api.HeldPage{}, nil
}

func (f *fakeSync) ResolveHeld(context.Context, api.Device, []uuid.UUID, bool, uuid.UUID) (api.Resolved, error) {
	return api.Resolved{}, nil
}

func (f *fakeSync) Pull(_ context.Context, d api.Device, cursor int64, limit int) (api.PullPage, error) {
	f.dev, f.cursor, f.limit = d, cursor, limit
	return api.PullPage{Changes: []api.Change{{Seq: 8, Entity: "product", EntityID: uuid.Nil, Op: "upsert", Data: json.RawMessage(`{"name":"Kopi"}`)}}, Cursor: 8, HasMore: true}, nil
}

func (f *fakeSync) Bootstrap(_ context.Context, d api.Device, token string) (api.BootstrapPage, error) {
	f.dev, f.token = d, token
	page := api.BootstrapPage{Cursor: 41, Entities: []api.Change{{Entity: "product", EntityID: uuid.Nil, Op: "upsert", Data: json.RawMessage(`{"price":9007199254740993}`)}}}
	if token == "" {
		page.NextToken = "t2"
	}
	return page, nil
}

// asDevice puts a device principal in front of the handlers, as the auth middleware would.
func asDevice(p auth.Principal, next nethttp.Handler) nethttp.Handler {
	return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if r.Header.Get("X-Test-Anonymous") == "" {
			r = r.WithContext(auth.WithPrincipal(r.Context(), p))
		}
		next.ServeHTTP(w, r)
	})
}

func syncServer(t *testing.T, f *fakeSync, p auth.Principal) *httptest.Server {
	t.Helper()
	h := apihttp.New(apihttp.Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), API: gen.Unimplemented{}, Sync: f})
	s := httptest.NewServer(asDevice(p, h))
	t.Cleanup(s.Close)
	return s
}

func TestSyncHandlers(t *testing.T) {
	dev := auth.Principal{Kind: auth.KindDevice, DeviceID: uuid.New(), OutletID: uuid.New(), BusinessID: uuid.New()}
	f := &fakeSync{}
	s := syncServer(t, f, dev)

	t.Run("push passes the device from the token and answers per mutation", func(t *testing.T) {
		id1, id2 := uuid.New(), uuid.New()
		body := `{"mutations":[
			{"mutation_id":"` + id1.String() + `","device_seq":1,"type":"order.complete","created_at":"2026-12-08T03:00:00.123Z","actor_id":"` + uuid.NewString() + `","payload":{"total":9007199254740993}},
			{"mutation_id":"` + id2.String() + `","device_seq":2,"type":"device.heartbeat","created_at":"2026-12-08T03:00:01Z","actor_id":"` + uuid.NewString() + `","payload":null}]}`
		f.results = []api.Outcome{api.Applied, api.NeedsReview}
		resp, out := do(t, "POST", s.URL+"/v1/sync/push", body, "Content-Type", "application/json")
		if resp.StatusCode != 200 {
			t.Fatalf("status %d: %s", resp.StatusCode, out)
		}
		if f.dev.BusinessID != dev.BusinessID || f.dev.ID != dev.DeviceID || f.dev.OutletID != dev.OutletID {
			t.Fatalf("device = %+v", f.dev)
		}
		if len(f.pushed) != 2 || f.pushed[0].ID != id1 || f.pushed[0].DeviceSeq != 1 {
			t.Fatalf("pushed = %+v", f.pushed)
		}
		// Big integers survive: the payload is passed on as the bytes the device sent.
		if !strings.Contains(string(f.pushed[0].Payload), "9007199254740993") {
			t.Fatalf("payload lost precision: %s", f.pushed[0].Payload)
		}
		if string(f.pushed[1].Payload) != "{}" {
			t.Fatalf("null payload = %q, want {}", f.pushed[1].Payload)
		}
		var got struct {
			ServerTime string `json:"server_time"`
			Results    []struct {
				MutationID string `json:"mutation_id"`
				Result     string `json:"result"`
			} `json:"results"`
		}
		if err := json.Unmarshal(out, &got); err != nil || len(got.Results) != 2 || got.Results[1].Result != "needs_review" || got.Results[0].MutationID != id1.String() || got.ServerTime == "" {
			t.Fatalf("answer: %s (%v)", out, err)
		}
	})

	t.Run("push puts the answer of a mutation next to its result", func(t *testing.T) {
		f.results, f.answers = []api.Outcome{api.Applied}, []map[string]any{{"note_required": true, "expected_cash": 545500, "result": "forged"}}
		t.Cleanup(func() { f.results, f.answers = nil, nil })
		body := `{"mutations":[{"mutation_id":"` + uuid.NewString() + `","device_seq":3,"type":"shift.close","created_at":"2026-12-08T03:00:00Z","actor_id":"` + uuid.NewString() + `","payload":{}}]}`
		resp, out := do(t, "POST", s.URL+"/v1/sync/push", body, "Content-Type", "application/json")
		if resp.StatusCode != 200 {
			t.Fatalf("status %d: %s", resp.StatusCode, out)
		}
		var got struct {
			Results []map[string]any `json:"results"`
		}
		if err := json.Unmarshal(out, &got); err != nil || len(got.Results) != 1 {
			t.Fatalf("answer: %s (%v)", out, err)
		}
		r := got.Results[0]
		if r["note_required"] != true || r["expected_cash"] != float64(545500) || r["result"] != "applied" {
			t.Fatalf("result = %v (a fixed field must win over the answer)", r)
		}
	})

	t.Run("push refuses bad bodies and big batches", func(t *testing.T) {
		resp, _ := do(t, "POST", s.URL+"/v1/sync/push", `not json`, "Content-Type", "application/json")
		if resp.StatusCode != 400 {
			t.Fatalf("bad json: %d", resp.StatusCode)
		}
		var b strings.Builder
		b.WriteString(`{"mutations":[`)
		for i := 0; i <= api.MaxBatch; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"mutation_id":"` + uuid.NewString() + `","device_seq":1,"type":"device.heartbeat","created_at":"2026-12-08T03:00:00Z","actor_id":"` + uuid.NewString() + `","payload":{}}`)
		}
		b.WriteString(`]}`)
		resp, out := do(t, "POST", s.URL+"/v1/sync/push", b.String(), "Content-Type", "application/json")
		if resp.StatusCode != 422 || !strings.Contains(string(out), "batch_too_large") {
			t.Fatalf("batch of %d: %d %s", api.MaxBatch+1, resp.StatusCode, out)
		}
	})

	t.Run("pull and bootstrap", func(t *testing.T) {
		resp, out := do(t, "GET", s.URL+"/v1/sync/pull?cursor=7&limit=100", "")
		if resp.StatusCode != 200 || f.cursor != 7 || f.limit != 100 {
			t.Fatalf("pull: %d %s (cursor %d limit %d)", resp.StatusCode, out, f.cursor, f.limit)
		}
		var page struct {
			Changes []struct {
				Seq    int64  `json:"seq"`
				Entity string `json:"entity"`
				Op     string `json:"op"`
			} `json:"changes"`
			Cursor  int64 `json:"cursor"`
			HasMore bool  `json:"has_more"`
		}
		if err := json.Unmarshal(out, &page); err != nil || len(page.Changes) != 1 || page.Changes[0].Seq != 8 || page.Cursor != 8 || !page.HasMore {
			t.Fatalf("page: %s (%v)", out, err)
		}
		if !strings.Contains(string(out), `"data":{"name":"Kopi"}`) {
			t.Fatalf("pull data missing: %s", out)
		}
		if resp, _ := do(t, "GET", s.URL+"/v1/sync/pull", ""); resp.StatusCode != 400 {
			t.Fatalf("missing cursor: %d", resp.StatusCode)
		}
		resp, out = do(t, "GET", s.URL+"/v1/sync/bootstrap", "")
		if resp.StatusCode != 200 || !strings.Contains(string(out), `"cursor":41`) || !strings.Contains(string(out), `"next_page_token":"t2"`) {
			t.Fatalf("bootstrap: %d %s", resp.StatusCode, out)
		}
		// Data keeps its exact digits; the page token goes through; the last page has a null token.
		if !strings.Contains(string(out), `"data":{"price":9007199254740993}`) || strings.Contains(string(out), `"seq"`) {
			t.Fatalf("bootstrap entity: %s", out)
		}
		resp, out = do(t, "GET", s.URL+"/v1/sync/bootstrap?page_token=t2", "")
		if resp.StatusCode != 200 || f.token != "t2" || !strings.Contains(string(out), `"next_page_token":null`) {
			t.Fatalf("last page: %d %s (token %q)", resp.StatusCode, out, f.token)
		}
	})

	t.Run("without a device principal nothing is served", func(t *testing.T) {
		resp, _ := do(t, "GET", s.URL+"/v1/sync/pull?cursor=0", "", "X-Test-Anonymous", "1")
		if resp.StatusCode != 401 {
			t.Fatalf("anonymous pull: %d", resp.StatusCode)
		}
	})
}
