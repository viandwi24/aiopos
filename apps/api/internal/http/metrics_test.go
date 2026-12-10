package http

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pos/api/internal/platform/metrics"
)

func scrape(h http.Handler, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/metrics", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMetricsEndpointIsClosedWithoutAToken(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	// Not configured: 404, as if the route did not exist.
	if rec := scrape(New(Deps{Log: log, Metrics: metrics.New()}), "whatever"); rec.Code != http.StatusNotFound {
		t.Fatalf("no token configured: %d", rec.Code)
	}
	h := New(Deps{Log: log, Metrics: metrics.New(), MetricsToken: "0123456789abcdef"})
	if rec := scrape(h, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no credential: %d", rec.Code)
	}
	if rec := scrape(h, "0123456789abcdeX"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", rec.Code)
	}
}

func TestMetricsCountRequestsByRoutePattern(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := New(Deps{Log: log, Metrics: metrics.New(), MetricsToken: "0123456789abcdef"})
	for i := 0; i < 3; i++ {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/healthz", nil))
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/no/such/path/with-an-id-123", nil))
	rec := scrape(h, "0123456789abcdef")
	if rec.Code != http.StatusOK {
		t.Fatalf("scrape: %d", rec.Code)
	}
	out := rec.Body.String()
	for _, want := range []string{
		`pos_http_requests_total{route="GET /healthz",method="GET",status="2xx"} 3`,
		`pos_http_requests_total{route="/",method="GET",status="4xx"} 1`,
		`pos_http_request_duration_seconds_count{route="GET /healthz"} 3`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "with-an-id-123") {
		t.Error("a URL path became a label value")
	}
}
