package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pos/api/internal/platform/metrics"
)

func TestMethodLabelIsAClosedSet(t *testing.T) {
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
		if methodLabel(m) != m {
			t.Fatalf("%s changed", m)
		}
	}
	for _, m := range []string{"AAAA1", "get", "PROPFIND", ""} {
		if methodLabel(m) != "other" {
			t.Fatalf("%q is not other", m)
		}
	}
}

func TestHTTPMetricsDoNotMakeASeriesPerMethod(t *testing.T) {
	reg := metrics.New()
	h := HTTPMetrics(reg)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	for i := 0; i < 50; i++ {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("TOKEN"+strings.Repeat("A", i+1), "/x", nil))
	}
	var b strings.Builder
	if err := reg.Write(&b); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(b.String(), "pos_http_requests_total{"); n != 1 {
		t.Fatalf("%d series for 50 odd methods, want 1:\n%s", n, b.String())
	}
	if !strings.Contains(b.String(), `method="other"`) {
		t.Fatal("odd methods are not labelled other")
	}
}
