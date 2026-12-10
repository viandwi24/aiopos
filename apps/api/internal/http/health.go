package http

import (
	"context"
	"net/http"
	"time"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/buildinfo"
	"pos/api/internal/platform/httpx"
)

// errNotReady is the problem /readyz returns while the instance cannot serve.
var errNotReady = apperr.New(apperr.KindUnavailable, "not_ready", "Server belum siap").WithRetryAfter(5)

// readyTimeout bounds the dependency checks so a hung database cannot hang the probe.
const readyTimeout = 2 * time.Second

// readiness is /readyz: 200 when the instance can take traffic, 503 problem otherwise.
// /healthz only says the process is alive; /readyz says it is useful.
func readiness(check func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if check != nil {
			ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
			defer cancel()
			if err := check(ctx); err != nil {
				httpx.LoggerFrom(r.Context()).Warn("not ready", "err", err)
				WriteNotReady(w, r)
				return
			}
		}
		httpx.WriteJSON(w, r, http.StatusOK, map[string]string{
			"status":  "ready",
			"version": buildinfo.Version,
			"commit":  buildinfo.Commit,
		})
	}
}

// WriteNotReady never includes the failing dependency's message: it is for the log, not the probe.
func WriteNotReady(w http.ResponseWriter, r *http.Request) {
	httpx.WriteProblem(w, r, errNotReady)
}
