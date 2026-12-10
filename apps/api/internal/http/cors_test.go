package http_test

import (
	"io"
	"log/slog"
	nethttp "net/http"
	"net/http/httptest"
	"testing"

	apihttp "pos/api/internal/http"
)

const corsAdmin = "https://int-localhouse-oxkeith-server-pos-admin.viandwi24.com"

func corsServer(origins ...string) nethttp.Handler {
	return apihttp.New(apihttp.Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), CORSAllowedOrigins: origins})
}

// The preflight of the browser login: the admin app asks to POST /v1/auth/login with credentials.
func TestPreflightToLoginIsAnswered(t *testing.T) {
	req := httptest.NewRequest(nethttp.MethodOptions, "/v1/auth/login", nil)
	req.Header.Set("Origin", corsAdmin)
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "content-type,x-csrf-token,idempotency-key")
	rec := httptest.NewRecorder()
	corsServer(corsAdmin).ServeHTTP(rec, req)
	if rec.Code != nethttp.StatusNoContent {
		t.Fatalf("status %d, want 204", rec.Code)
	}
	h := rec.Header()
	if h.Get("Access-Control-Allow-Origin") != corsAdmin || h.Get("Access-Control-Allow-Credentials") != "true" ||
		h.Get("Access-Control-Allow-Methods") == "" || h.Get("Access-Control-Allow-Headers") == "" || h.Get("Access-Control-Max-Age") != "600" {
		t.Fatalf("headers %v", h)
	}
}

func TestPreflightFromUnregisteredOriginGetsNoCORS(t *testing.T) {
	req := httptest.NewRequest(nethttp.MethodOptions, "/v1/auth/login", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rec := httptest.NewRecorder()
	corsServer(corsAdmin).ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Allow-Origin %q for an unregistered origin", got)
	}
	if rec.Code == nethttp.StatusNoContent {
		t.Fatal("preflight must not succeed")
	}
}

func TestCORSErrorResponsesCarryTheHeadersToo(t *testing.T) {
	// A 404 from the router must still be readable by the app, so it can show the problem.
	req := httptest.NewRequest(nethttp.MethodGet, "/v1/nope", nil)
	req.Header.Set("Origin", corsAdmin)
	rec := httptest.NewRecorder()
	corsServer(corsAdmin).ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != corsAdmin {
		t.Fatalf("headers %v", rec.Header())
	}
}
