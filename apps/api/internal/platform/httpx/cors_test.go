package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const adminOrigin = "https://int-localhouse-oxkeith-server-pos-admin.viandwi24.com"

func corsHandler(origins ...string) http.Handler {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	return CORS(origins)(next)
}

func preflight(h http.Handler, origin string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodOptions, "/v1/auth/login", nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "content-type,x-csrf-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCORSPreflightFromAllowedOrigin(t *testing.T) {
	rec := preflight(corsHandler(adminOrigin), adminOrigin)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d, want 204", rec.Code)
	}
	want := map[string]string{
		"Access-Control-Allow-Origin":      adminOrigin,
		"Access-Control-Allow-Credentials": "true",
		"Access-Control-Allow-Methods":     CORSMethods,
		"Access-Control-Allow-Headers":     CORSHeaders,
		"Access-Control-Max-Age":           "600",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if !strings.Contains(strings.Join(rec.Header().Values("Vary"), ","), "Origin") {
		t.Errorf("Vary %v lacks Origin", rec.Header().Values("Vary"))
	}
	for _, h := range []string{"Content-Type", "X-Business-Id", "If-Match", "Idempotency-Key", "X-CSRF-Token"} {
		if !strings.Contains(CORSHeaders, h) {
			t.Errorf("allowed headers lack %s", h)
		}
	}
}

func TestCORSUnlistedOriginGetsNoHeaders(t *testing.T) {
	h := corsHandler(adminOrigin)
	for _, origin := range []string{"https://evil.example.com", "http://int-localhouse-oxkeith-server-pos-admin.viandwi24.com", adminOrigin + ":8443", "null"} {
		rec := preflight(h, origin)
		for k := range rec.Header() {
			if strings.HasPrefix(k, "Access-Control-") {
				t.Errorf("origin %q got %s", origin, k)
			}
		}
		if rec.Code == http.StatusNoContent {
			t.Errorf("origin %q: preflight answered 204", origin)
		}
		if got := rec.Header().Get("Vary"); got != "Origin" {
			t.Errorf("origin %q: Vary %q", origin, got)
		}
	}
}

func TestCORSActualRequest(t *testing.T) {
	h := corsHandler(adminOrigin)
	req := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
	req.Header.Set("Origin", adminOrigin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTeapot {
		t.Fatalf("status %d: the request must reach the handler", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != adminOrigin || rec.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("headers %v", rec.Header())
	}
	// Report exports name their file in Content-Disposition and rate limits answer Retry-After;
	// the admin web on another origin can only read them when they are exposed.
	for _, name := range []string{"ETag", "Content-Disposition", "Retry-After"} {
		if !strings.Contains(rec.Header().Get("Access-Control-Expose-Headers"), name) {
			t.Fatalf("expose %q lacks %s", rec.Header().Get("Access-Control-Expose-Headers"), name)
		}
	}
	// Without an Origin (curl, the app on the same host) nothing is added.
	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("no Origin, no CORS headers")
	}
}

func TestCORSOffWhenNoOrigins(t *testing.T) {
	rec := preflight(corsHandler(), adminOrigin)
	if rec.Code != http.StatusTeapot || len(rec.Header()) != 0 {
		t.Fatalf("CORS must be off: %d %v", rec.Code, rec.Header())
	}
}

func TestParseOrigins(t *testing.T) {
	got, err := ParseOrigins(" https://A.example.com/ , http://localhost:5173,https://a.example.com,")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "https://a.example.com" || got[1] != "http://localhost:5173" {
		t.Fatalf("got %v", got)
	}
	if got, err := ParseOrigins(""); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	for _, bad := range []string{"*", "https://*.example.com", "example.com", "ftp://example.com", "https://example.com/app", "https://example.com?x=1", "https://u:p@example.com", "https://"} {
		if _, err := ParseOrigins(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
