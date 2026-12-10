package httpx

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// CORSMethods, CORSHeaders and CORSExpose are what a browser app on another origin may use and read.
// Keep CORSHeaders in step with the headers the clients send (openapi.yaml, authmw.go).
const (
	CORSMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"
	CORSHeaders = "Content-Type, Authorization, X-Business-Id, X-CSRF-Token, If-Match, Idempotency-Key, X-Request-Id"
	CORSExpose  = "ETag, X-Request-Id, Idempotent-Replayed, Retry-After, Content-Disposition"
	corsMaxAge  = "600"
)

// CORS lets browser apps served from the given origins call the API with their session cookie
// (login from the admin and cashier web apps, which live on other hosts than the API).
//
// Origins match exactly: scheme, host and port, no wildcard, because credentials are allowed. An
// empty list turns CORS off and the middleware does nothing. A preflight from an allowed origin is
// answered 204 here, before authentication and routing, since a preflight carries no credentials.
// A request from any other origin gets no Access-Control-* header, so the browser refuses it.
func CORS(allowed []string) Middleware {
	if len(allowed) == 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	ok := make(map[string]bool, len(allowed))
	for _, o := range allowed {
		ok[o] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			// The answer depends on Origin, so a cache must not reuse it for another origin.
			h.Add("Vary", "Origin")
			origin := r.Header.Get("Origin")
			if origin == "" || !ok[origin] {
				next.ServeHTTP(w, r)
				return
			}
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				h.Add("Vary", "Access-Control-Request-Method")
				h.Add("Vary", "Access-Control-Request-Headers")
				h.Set("Access-Control-Allow-Methods", CORSMethods)
				h.Set("Access-Control-Allow-Headers", CORSHeaders)
				h.Set("Access-Control-Max-Age", corsMaxAge)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			h.Set("Access-Control-Expose-Headers", CORSExpose)
			next.ServeHTTP(w, r)
		})
	}
}

// ParseOrigins turns a comma-separated list of origins into the exact strings a browser sends in
// the Origin header. It refuses a wildcard, a path, a query and anything that is not http(s).
func ParseOrigins(list string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(list, ",") {
		o := strings.TrimSpace(raw)
		if o == "" {
			continue
		}
		clean, err := cleanOrigin(o)
		if err != nil {
			return nil, err
		}
		if !seen[clean] {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out, nil
}

func cleanOrigin(o string) (string, error) {
	bad := fmt.Errorf("CORS_ALLOWED_ORIGINS: %q is not an origin like https://admin.example.com (no wildcard, no path)", o)
	if strings.Contains(o, "*") {
		return "", bad
	}
	u, err := url.Parse(o)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", bad
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), nil
}
