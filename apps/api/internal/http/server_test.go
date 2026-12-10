package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	apihttp "pos/api/internal/http"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/httpx"
)

func newServer(t *testing.T, d apihttp.Deps) *httptest.Server {
	t.Helper()
	if d.Log == nil {
		d.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s := httptest.NewServer(apihttp.New(d))
	t.Cleanup(s.Close)
	return s
}

func do(t *testing.T, method, url, body string, hdr ...string) (*nethttp.Response, []byte) {
	t.Helper()
	req, err := nethttp.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func problem(t *testing.T, resp *nethttp.Response, body []byte) httpx.Problem {
	t.Helper()
	if ct := resp.Header.Get("Content-Type"); ct != httpx.ProblemContentType {
		t.Fatalf("content-type %q, body %s", ct, body)
	}
	var p httpx.Problem
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHealthAndReadiness(t *testing.T) {
	var ready atomic.Bool
	s := newServer(t, apihttp.Deps{Ready: func(context.Context) error {
		if ready.Load() {
			return nil
		}
		return errors.New("db down: password=hunter2")
	}})

	for _, path := range []string{"/healthz", "/health"} {
		resp, body := do(t, "GET", s.URL+path, "")
		if resp.StatusCode != 200 || !strings.Contains(string(body), `"status":"ok"`) {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, body)
		}
	}

	resp, body := do(t, "GET", s.URL+"/readyz", "")
	p := problem(t, resp, body)
	if resp.StatusCode != 503 || p.Code != "not_ready" || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("not ready: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "hunter2") {
		t.Fatal("dependency error text leaked to the probe")
	}

	ready.Store(true)
	if resp, body := do(t, "GET", s.URL+"/readyz", ""); resp.StatusCode != 200 || !strings.Contains(string(body), `"status":"ready"`) {
		t.Fatalf("ready: %d %s", resp.StatusCode, body)
	}
}

func TestEveryResponseCarriesRequestID(t *testing.T) {
	s := newServer(t, apihttp.Deps{})
	resp, _ := do(t, "GET", s.URL+"/healthz", "")
	if resp.Header.Get("X-Request-Id") == "" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers: %v", resp.Header)
	}
}

func TestUnknownRouteIsProblemJSON(t *testing.T) {
	s := newServer(t, apihttp.Deps{})
	resp, body := do(t, "GET", s.URL+"/v1/nope", "")
	if p := problem(t, resp, body); resp.StatusCode != 404 || p.Code != "not_found" {
		t.Fatalf("got %d %+v", resp.StatusCode, p)
	}
}

func TestUnbuiltOperationAnswers501(t *testing.T) {
	s := newServer(t, apihttp.Deps{})
	resp, body := do(t, "POST", s.URL+"/v1/sync/push", `{}`)
	if p := problem(t, resp, body); resp.StatusCode != 501 || p.Code != "not_implemented" {
		t.Fatalf("got %d %+v", resp.StatusCode, p)
	}
}

func TestBadParameterIsProblemJSON(t *testing.T) {
	s := newServer(t, apihttp.Deps{})
	// Idempotency-Key is required on POST /products; the generated wrapper rejects it and
	// httpx.ErrorHandler turns that into the standard problem.
	resp, body := do(t, "POST", s.URL+"/v1/products", `{}`, "X-Business-Id", "0197b3a0-0000-7000-8000-000000000009")
	if p := problem(t, resp, body); resp.StatusCode != 400 || p.Code != "bad_request" {
		t.Fatalf("got %d %s", resp.StatusCode, body)
	}
}

type productsAPI struct {
	gen.Unimplemented
	created atomic.Int32
}

func (a *productsAPI) PostProducts(w nethttp.ResponseWriter, r *nethttp.Request, _ gen.PostProductsParams) {
	n := a.created.Add(1)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(nethttp.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]int32{"created": n})
}

func TestIdempotencyThroughTheFullStack(t *testing.T) {
	api := &productsAPI{}
	s := newServer(t, apihttp.Deps{API: api, Idempotency: &httpx.MemoryIdempotencyStore{}})
	const key = "0197b3a0-0000-7000-8000-000000000001"
	hdr := []string{"Idempotency-Key", key, "X-Business-Id", "0197b3a0-0000-7000-8000-000000000009", "Authorization", "Bearer t"}

	r1, b1 := do(t, "POST", s.URL+"/v1/products", `{"name":"Kopi"}`, hdr...)
	r2, b2 := do(t, "POST", s.URL+"/v1/products", `{"name":"Kopi"}`, hdr...)
	if r1.StatusCode != 201 || r2.StatusCode != 201 || string(b1) != string(b2) || api.created.Load() != 1 {
		t.Fatalf("replay failed: %d %d %q %q created=%d", r1.StatusCode, r2.StatusCode, b1, b2, api.created.Load())
	}
	r3, b3 := do(t, "POST", s.URL+"/v1/products", `{"name":"Teh"}`, hdr...)
	if p := problem(t, r3, b3); r3.StatusCode != 422 || p.Code != "idempotency_key_reused" {
		t.Fatalf("different body: %d %s", r3.StatusCode, b3)
	}
}

func TestOversizedBodyIs413(t *testing.T) {
	s := newServer(t, apihttp.Deps{})
	resp, body := do(t, "POST", s.URL+"/v1/sync/push", strings.Repeat("x", apihttp.MaxBodyBytes+1))
	if p := problem(t, resp, body); resp.StatusCode != 413 || p.Code != "payload_too_large" {
		t.Fatalf("got %d %s", resp.StatusCode, body)
	}
}
