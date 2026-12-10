package main

import (
	"context"
	"runtime"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pos/api/internal/platform/metrics"
	"pos/api/internal/platform/tenant"
)

// newMetrics is the registry served on GET /metrics. The per-request and per-mutation counters are
// added by the HTTP layer; these are the numbers only the process or the database knows
// (docs/engineering/observability.md section 3: the outbox that has not been published).
func newMetrics(pool *pgxpool.Pool) *metrics.Registry {
	reg := metrics.New()
	run := tenant.New(pool)

	// One query per scrape, shared by both outbox gauges.
	var cached struct {
		mu     sync.Mutex
		at     time.Time
		n, age float64
	}
	outbox := func() (n, age float64) {
		cached.mu.Lock()
		defer cached.mu.Unlock()
		if time.Since(cached.at) < 5*time.Second {
			return cached.n, cached.age
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		err := run.ScanTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*), coalesce(extract(epoch from now() - min(recorded_at)), 0)
				from outbox_events where published_at is null`).Scan(&n, &age)
		})
		if err != nil {
			return -1, -1 // unknown: the alert treats a negative value as "cannot tell"
		}
		cached.at, cached.n, cached.age = time.Now(), n, age
		return n, age
	}
	reg.Gauge("pos_outbox_unpublished", "Outbox events not yet published, all businesses (-1: unknown).", func() float64 { n, _ := outbox(); return n })
	reg.Gauge("pos_outbox_oldest_age_seconds", "Age of the oldest unpublished outbox event (-1: unknown).", func() float64 { _, a := outbox(); return a })
	reg.Gauge("pos_db_pool_acquired_conns", "Database connections in use.", func() float64 { return float64(pool.Stat().AcquiredConns()) })
	reg.Gauge("pos_db_pool_max_conns", "Database pool size limit.", func() float64 { return float64(pool.Stat().MaxConns()) })
	reg.Gauge("pos_go_goroutines", "Goroutines.", func() float64 { return float64(runtime.NumGoroutine()) })
	reg.Gauge("pos_go_heap_alloc_bytes", "Heap bytes in use.", func() float64 {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return float64(m.HeapAlloc)
	})
	return reg
}
