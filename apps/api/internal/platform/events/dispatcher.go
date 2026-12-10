package events

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/tenant"
)

// ActiveModules returns the keys of the modules active for the business of tx
// (business_modules: status active, or a trial that has not ended). ctx carries the business
// (tenant.BusinessID).
type ActiveModules func(ctx context.Context, tx pgx.Tx) (map[string]bool, error)

// Config tunes the dispatcher. The zero value is usable.
type Config struct {
	Batch       int           // events read per page (default 100)
	MaxPages    int           // pages read per business per pass (default 10): a stuck subscriber cannot hide what comes after it, nor make one pass endless
	MaxBusiness int           // businesses served per pass (default 200)
	MaxAttempts int           // failures before a delivery is parked as dead (default 8)
	BaseBackoff time.Duration // wait after the first failure, doubled each time (default 5s)
	MaxBackoff  time.Duration // cap of the wait (default 15m)
	Now         func() time.Time
	Logger      *slog.Logger
}

func (c Config) withDefaults() Config {
	if c.Batch <= 0 {
		c.Batch = 100
	}
	if c.MaxPages <= 0 {
		c.MaxPages = 10
	}
	if c.MaxBusiness <= 0 {
		c.MaxBusiness = 200
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 8
	}
	if c.BaseBackoff <= 0 {
		c.BaseBackoff = 5 * time.Second
	}
	if c.MaxBackoff <= 0 {
		c.MaxBackoff = 15 * time.Minute
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	return c
}

// Stats is the outcome of one Dispatch pass.
type Stats struct {
	Businesses int // businesses with pending events
	Delivered  int // subscriber runs that committed
	Failed     int // subscriber runs that failed and will be retried
	Dead       int // deliveries parked after MaxAttempts
	Published  int // events fully handled and marked published
}

// Dispatcher delivers outbox events to the subscribers of a Bus.
type Dispatcher struct {
	runner *tenant.Runner
	bus    *Bus
	active ActiveModules
	cfg    Config
}

// NewDispatcher wires a dispatcher. active decides which modules receive events for a business.
func NewDispatcher(runner *tenant.Runner, bus *Bus, active ActiveModules, cfg Config) *Dispatcher {
	return &Dispatcher{runner: runner, bus: bus, active: active, cfg: cfg.withDefaults()}
}

// Dispatch makes one pass over the pending events of every business. It is safe to run in two
// instances at once: a delivery is claimed by a unique row, so a subscriber's effect runs once.
func (d *Dispatcher) Dispatch(ctx context.Context) (Stats, error) {
	var st Stats
	var businesses []uuid.UUID
	// Random order: with more than MaxBusiness businesses waiting, a business whose events keep
	// failing must not take the same slots in every pass and starve the others.
	err := d.runner.ScanTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
select business_id from outbox_events
where published_at is null and tx_id < pg_snapshot_xmin(pg_current_snapshot())
group by business_id
order by random()
limit $1`, d.cfg.MaxBusiness)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			businesses = append(businesses, id)
		}
		return rows.Err()
	})
	if err != nil {
		return st, fmt.Errorf("scan outbox: %w", err)
	}
	st.Businesses = len(businesses)

	var firstErr error
	for _, id := range businesses {
		if ctx.Err() != nil {
			return st, ctx.Err()
		}
		if err := d.dispatchBusiness(ctx, id, &st); err != nil {
			d.cfg.Logger.Error("outbox: business pass failed", "business_id", id, "err", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return st, firstErr
}

type delivery struct {
	status   string
	attempts int
	next     *time.Time
}

type deliveryKey struct {
	event      uuid.UUID
	subscriber string
}

// dispatchBusiness reads the pending events of one business page by page (oldest first) and hands
// each to its subscribers. Order is kept per subscriber: once a subscriber is stuck on an event
// (failed and waiting, or just failed), `blocked` holds it back for every later event, on this page
// and the next ones, while the other subscribers carry on. Pages are what keep one stuck subscriber
// from hiding the events behind the first Batch ones from everybody else.
func (d *Dispatcher) dispatchBusiness(ctx context.Context, businessID uuid.UUID, st *Stats) error {
	now := d.cfg.Now()
	blocked := map[string]bool{} // subscriber -> an earlier event is not settled: keep the order
	var (
		active map[string]bool
		after  *cursor
	)
	for page := 0; page < d.cfg.MaxPages; page++ {
		var (
			evs        []Event
			next       *cursor
			deliveries map[deliveryKey]delivery
		)
		err := d.runner.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			if evs, next, err = loadPending(ctx, tx, after, d.cfg.Batch); err != nil {
				return err
			}
			if len(evs) == 0 {
				return nil
			}
			ids := make([]uuid.UUID, len(evs))
			for i, e := range evs {
				ids[i] = e.ID
			}
			if deliveries, err = loadDeliveries(ctx, tx, ids); err != nil {
				return err
			}
			if active == nil {
				active, err = d.active(tenant.WithBusiness(ctx, businessID), tx)
			}
			return err
		})
		if err != nil {
			return fmt.Errorf("load pending events: %w", err)
		}
		if len(evs) == 0 {
			return nil
		}

		var settled []uuid.UUID
		for _, ev := range evs {
			allSettled := true
			for _, sub := range d.bus.For(ev.Type) {
				if sub.Module != "" && !active[sub.Module] {
					continue // module off for this business: no delivery, nothing to wait for
				}
				cur := deliveries[deliveryKey{ev.ID, sub.Name}]
				if cur.status == "done" || cur.status == "dead" {
					continue
				}
				if blocked[sub.Name] || (cur.status == "failed" && cur.next != nil && cur.next.After(now)) {
					blocked[sub.Name] = true
					allSettled = false
					continue
				}
				switch d.deliver(ctx, businessID, ev, sub, cur.attempts) {
				case outcomeDone:
					st.Delivered++
				case outcomeDead:
					st.Dead++ // parked: later events may pass
				default:
					st.Failed++
					blocked[sub.Name] = true
					allSettled = false
				}
			}
			if allSettled {
				settled = append(settled, ev.ID)
			}
		}
		if len(settled) > 0 {
			err = d.runner.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `update outbox_events set published_at = now() where id = any($1) and published_at is null`, settled)
				return err
			})
			if err != nil {
				return fmt.Errorf("mark published: %w", err)
			}
			st.Published += len(settled)
		}
		if len(evs) < d.cfg.Batch {
			return nil // that was the last page
		}
		after = next
	}
	return nil
}

type outcome int

const (
	outcomeDone outcome = iota
	outcomeFailed
	outcomeDead
)

// deliver runs one subscriber for one event in a transaction of its own. The effect and the
// "done" row commit together; on failure everything the handler wrote is rolled back and the failure
// is recorded separately. Nothing here can touch the transaction that published the event.
func (d *Dispatcher) deliver(ctx context.Context, businessID uuid.UUID, ev Event, sub Subscription, attempts int) outcome {
	err := safely(func() error {
		return d.runner.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
			var claimed bool
			err := tx.QueryRow(ctx, `
insert into event_deliveries (business_id, event_id, subscriber, status, attempts)
values ($1, $2, $3, 'done', 1)
on conflict (business_id, event_id, subscriber) do update
   set status = 'done', attempts = event_deliveries.attempts + 1,
       last_error = null, next_attempt_at = null, updated_at = now()
 where event_deliveries.status = 'failed'
returning true`, businessID, ev.ID, sub.Name).Scan(&claimed)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // another instance already finished it
			}
			if err != nil {
				return fmt.Errorf("claim delivery: %w", err)
			}
			return sub.Handle(ctx, tx, ev)
		})
	})
	if err == nil {
		return outcomeDone
	}
	if ctx.Err() != nil {
		return outcomeFailed // shutting down: not the subscriber's fault, do not count an attempt
	}

	n := attempts + 1
	status, next := "failed", d.cfg.Now().Add(d.backoff(n))
	if n >= d.cfg.MaxAttempts {
		status = "dead"
		d.cfg.Logger.Error("outbox: delivery parked after repeated failures",
			"business_id", businessID, "event_id", ev.ID, "type", ev.Type, "subscriber", sub.Name, "attempts", n, "err", err)
	} else {
		d.cfg.Logger.Warn("outbox: subscriber failed, will retry",
			"business_id", businessID, "event_id", ev.ID, "type", ev.Type, "subscriber", sub.Name, "attempt", n, "err", err)
	}
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	rerr := d.runner.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
insert into event_deliveries (business_id, event_id, subscriber, status, attempts, last_error, next_attempt_at)
values ($1, $2, $3, $4, $5, $6, $7)
on conflict (business_id, event_id, subscriber) do update
   set status = excluded.status, attempts = excluded.attempts, last_error = excluded.last_error,
       next_attempt_at = excluded.next_attempt_at, updated_at = now()
 where event_deliveries.status = 'failed'`,
			businessID, ev.ID, sub.Name, status, n, msg, next)
		return err
	})
	if rerr != nil {
		d.cfg.Logger.Error("outbox: cannot record delivery failure", "event_id", ev.ID, "subscriber", sub.Name, "err", rerr)
	}
	if status == "dead" {
		return outcomeDead
	}
	return outcomeFailed
}

func (d *Dispatcher) backoff(attempt int) time.Duration {
	w := d.cfg.BaseBackoff
	for i := 1; i < attempt && w < d.cfg.MaxBackoff; i++ {
		w *= 2
	}
	if w > d.cfg.MaxBackoff {
		w = d.cfg.MaxBackoff
	}
	return w
}

// safely turns a panic in a subscriber into an error: a broken module must not crash the server.
func safely(fn func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("subscriber panicked: %v", p)
		}
	}()
	return fn()
}

// cursor is the position of the last event of a page: the next page starts after it.
type cursor struct {
	txID       string // xid8 as text
	recordedAt time.Time
	id         uuid.UUID
}

// loadPending reads up to limit events after the cursor (nil = from the start) in delivery order,
// and returns the cursor to continue from.
func loadPending(ctx context.Context, tx pgx.Tx, after *cursor, limit int) ([]Event, *cursor, error) {
	const q = `
select id, type, version, business_id, outlet_id, device_id, actor_id, occurred_at, recorded_at, payload, tx_id::text
from outbox_events
where published_at is null and tx_id < pg_snapshot_xmin(pg_current_snapshot())
  and ($2::text is null or (tx_id, recorded_at, id) > ($2::text::xid8, $3::timestamptz, $4::uuid))
order by tx_id, recorded_at, id
limit $1`
	var (
		txID *string
		rec  *time.Time
		id   *uuid.UUID
	)
	if after != nil {
		txID, rec, id = &after.txID, &after.recordedAt, &after.id
	}
	rows, err := tx.Query(ctx, q, limit, txID, rec, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var (
		out  []Event
		last *cursor
	)
	for rows.Next() {
		var e Event
		var payload []byte
		var c cursor
		if err := rows.Scan(&e.ID, &e.Type, &e.Version, &e.BusinessID, &e.OutletID, &e.DeviceID, &e.ActorID, &e.OccurredAt, &e.RecordedAt, &payload, &c.txID); err != nil {
			return nil, nil, err
		}
		e.Payload = payload
		c.recordedAt, c.id = e.RecordedAt, e.ID
		last = &c
		out = append(out, e)
	}
	return out, last, rows.Err()
}

func loadDeliveries(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[deliveryKey]delivery, error) {
	rows, err := tx.Query(ctx, `select event_id, subscriber, status, attempts, next_attempt_at from event_deliveries where event_id = any($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[deliveryKey]delivery{}
	for rows.Next() {
		var k deliveryKey
		var dl delivery
		if err := rows.Scan(&k.event, &k.subscriber, &dl.status, &dl.attempts, &dl.next); err != nil {
			return nil, err
		}
		out[k] = dl
	}
	return out, rows.Err()
}
