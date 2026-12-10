package http

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"time"

	"pos/api/internal/core/sync/api"
	"pos/api/internal/platform/metrics"
)

// metricsHandler is GET /metrics, Prometheus text format. It is outside /v1 and the OpenAPI
// contract, and it is closed unless a token is configured: with an empty token it answers 404, with
// one it needs "Authorization: Bearer <token>". The scraper is the only client.
func metricsHandler(reg *metrics.Registry, token string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if reg == nil || token == "" {
			http.NotFound(w, r)
			return
		}
		got, ok := bearer(r)
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = reg.Write(w)
	}
}

// syncMetrics are the sync health numbers of observability.md section 3. Labels are the mutation
// type (a known one, else "unknown") and the outcome or code the server chose: all bounded.
type syncMetrics struct {
	mutations *metrics.Counter
	codes     *metrics.Counter
	lag       *metrics.Histogram
	pending   *metrics.Histogram
}

// lagBuckets are seconds between a mutation's created_at and its arrival: the 10 minute line of the
// "median lag" alert, up to a day offline.
var lagBuckets = []float64{1, 5, 30, 60, 300, 600, 1800, 3600, 14400, 86400}

func newSyncMetrics(reg *metrics.Registry) *syncMetrics {
	if reg == nil {
		return nil
	}
	return &syncMetrics{
		mutations: reg.Counter("pos_sync_mutations_total", "Pushed mutations by type and outcome (applied, duplicate, needs_review, rejected, retry).", "type", "outcome"),
		codes:     reg.Counter("pos_sync_mutation_codes_total", "Pushed mutations that were not plainly applied, by outcome and code (total_mismatch, number_conflict, ...).", "outcome", "code"),
		lag:       reg.Histogram("pos_sync_mutation_lag_seconds", "Seconds between a mutation being made on the device and the server receiving it.", lagBuckets),
		pending:   reg.Histogram("pos_device_outbox_pending", "Mutations waiting in a device outbox, as reported by device.heartbeat.", []float64{0, 1, 10, 50, 100, 250, 500, 1000, 5000}),
	}
}

// observe records one push. A nil receiver records nothing.
func (m *syncMetrics) observe(in []api.Mutation, results []api.Result, now time.Time) {
	if m == nil {
		return
	}
	byID := make(map[string]api.Mutation, len(in))
	for _, x := range in {
		byID[x.ID.String()] = x
	}
	for _, res := range results {
		typ := "unknown"
		if x, ok := byID[res.MutationID.String()]; ok && res.Code != "unsupported_type" {
			typ = x.Type
			if res.Outcome == api.Applied {
				m.lag.Observe(now.Sub(x.CreatedAt).Seconds())
				if x.Type == "device.heartbeat" {
					var p struct {
						Pending int `json:"pending_mutations"`
					}
					if json.Unmarshal(x.Payload, &p) == nil {
						m.pending.Observe(float64(p.Pending))
					}
				}
			}
		}
		m.mutations.Inc(typ, string(res.Outcome))
		if res.Code != "" && res.Outcome != api.Applied && res.Outcome != api.Duplicate {
			m.codes.Inc(string(res.Outcome), res.Code)
		}
	}
}
