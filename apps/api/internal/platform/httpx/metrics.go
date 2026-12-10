package httpx

import (
	"net/http"
	"strconv"
	"time"

	"pos/api/internal/platform/metrics"
)

// HTTPMetrics counts requests and times them per route pattern and status
// (observability.md section 3: latency and error rate per route). The label is the mux pattern,
// never the URL, so ids and tokens cannot become label values.
func HTTPMetrics(reg *metrics.Registry) Middleware {
	requests := reg.Counter("pos_http_requests_total", "HTTP requests by route pattern, method and status class.", "route", "method", "status")
	seconds := reg.Histogram("pos_http_request_duration_seconds", "HTTP request duration by route pattern.", nil, "route")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, r)
			route := r.Pattern
			if route == "" {
				route = "unmatched"
			}
			requests.Inc(route, methodLabel(r.Method), strconv.Itoa(sw.status/100)+"xx")
			seconds.Observe(time.Since(start).Seconds(), route)
		})
	}
}

// methodLabel maps the request method to a closed set: the server accepts any token as a method, so the raw value
// would let one client create a new series per request.
func methodLabel(m string) string {
	switch m {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions:
		return m
	}
	return "other"
}
