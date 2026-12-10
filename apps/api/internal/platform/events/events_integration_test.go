//go:build integration

package events_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

var t0 = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

type world struct {
	db   *dbtest.DB
	run  *tenant.Runner
	biz  uuid.UUID
	biz2 uuid.UUID
	bus  *events.Bus
	now  time.Time
	on   map[uuid.UUID]map[string]bool // modules active per business
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	d := dbtest.New(t)
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	w := &world{db: d, run: tenant.New(d.App), bus: events.NewBus(), now: t0, on: map[uuid.UUID]map[string]bool{}}
	for _, b := range []*uuid.UUID{&w.biz, &w.biz2} {
		*b = uuid.New()
		if err := g.Seed(ctx, d.Owner, *b); err != nil {
			t.Fatal(err)
		}
		w.on[*b] = map[string]bool{}
	}
	// The generator filled every table; these tests start with no events and no deliveries.
	for _, tb := range []string{"event_deliveries", "outbox_events", "change_log"} {
		if _, err := d.Owner.Exec(ctx, "delete from "+tb); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w *world) dispatcher(cfg events.Config) *events.Dispatcher {
	cfg.Now = func() time.Time { return w.now }
	return events.NewDispatcher(w.run, w.bus, func(ctx context.Context, tx pgx.Tx) (map[string]bool, error) {
		id, _ := tenant.BusinessID(ctx)
		return w.on[id], nil
	}, cfg)
}

// sell is a stand-in for a core transaction: it changes core data (a change_log row) and announces
// the event in the same transaction.
func (w *world) sell(t *testing.T, biz uuid.UUID, typ string) (events.Event, uuid.UUID) {
	t.Helper()
	ev, err := events.New(typ, biz, map[string]any{"total": 15000})
	if err != nil {
		t.Fatal(err)
	}
	row := uuid.New()
	err = w.run.Tx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into change_log (business_id, entity, entity_id, op) values ($1, 'order', $2, 'upsert')`, biz, row); err != nil {
			return err
		}
		return events.Publish(ctx, tx, ev)
	})
	if err != nil {
		t.Fatal(err)
	}
	return ev, row
}

func (w *world) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := w.db.Owner.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (w *world) delivery(t *testing.T, ev events.Event, sub string) (status string, attempts int, next *time.Time) {
	t.Helper()
	err := w.db.Owner.QueryRow(context.Background(),
		`select status, attempts, next_attempt_at from event_deliveries where event_id = $1 and subscriber = $2`, ev.ID, sub).Scan(&status, &attempts, &next)
	if err != nil {
		t.Fatalf("delivery of %s to %s: %v", ev.Type, sub, err)
	}
	return
}

// dispatch runs one pass once every event written so far is past the horizon. The horizon is the
// oldest open transaction of the whole Postgres server, and `go test` runs other packages' tests
// against the same server, so without this wait a test could meet an event "too early". Production
// behaves the same way on purpose: a long transaction delays delivery, never reorders it.
func (w *world) dispatch(t *testing.T, d *events.Dispatcher) (events.Stats, error) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for w.count(t, `select count(*) from outbox_events where published_at is null and tx_id >= pg_snapshot_xmin(pg_current_snapshot())`) > 0 {
		if time.Now().After(deadline) {
			t.Fatal("events stayed behind the horizon for 20 s")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return d.Dispatch(context.Background())
}

func (w *world) published(t *testing.T, ev events.Event) bool {
	t.Helper()
	return w.count(t, `select count(*) from outbox_events where id = $1 and published_at is not null`, ev.ID) == 1
}

func subscribe(t *testing.T, w *world, name, module string, h events.Handler, types ...string) {
	t.Helper()
	if err := w.bus.Subscribe(events.Subscription{Name: name, Module: module, Types: types, Handle: h}); err != nil {
		t.Fatal(err)
	}
}

// Acceptance (#18): a failing module subscriber does not undo the core transaction.
func TestSubscriberFailureDoesNotUndoCore(t *testing.T) {
	w := newWorld(t)
	w.on[w.biz]["fnb.tables"] = true
	var calls atomic.Int32
	subscribe(t, w, "fnb.tables/occupy", "fnb.tables", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		calls.Add(1)
		// A write the failure must take back with it.
		if _, err := tx.Exec(ctx, `insert into change_log (business_id, entity, entity_id, op) values ($1, 'table', $2, 'upsert')`, ev.BusinessID, uuid.New()); err != nil {
			return err
		}
		return errors.New("table service is down")
	}, "order.saved_open")

	ev, row := w.sell(t, w.biz, "order.saved_open")
	d := w.dispatcher(events.Config{})
	st, err := w.dispatch(t, d)
	if err != nil {
		t.Fatalf("a subscriber failure is not a dispatcher error: %v", err)
	}
	if st.Failed != 1 || st.Published != 0 || calls.Load() != 1 {
		t.Fatalf("stats %+v, calls %d", st, calls.Load())
	}
	if w.count(t, `select count(*) from change_log where entity_id = $1`, row) != 1 {
		t.Fatal("the core change was rolled back by a module failure")
	}
	if w.count(t, `select count(*) from change_log where entity = 'table'`) != 0 {
		t.Fatal("the failed subscriber's own write survived its rollback")
	}
	status, attempts, next := w.delivery(t, ev, "fnb.tables/occupy")
	if status != "failed" || attempts != 1 || next == nil || !next.After(t0) {
		t.Fatalf("delivery %s attempts %d next %v", status, attempts, next)
	}
	if w.published(t, ev) {
		t.Fatal("an undelivered event must stay in the outbox")
	}
}

func TestRetryAfterBackoffThenDone(t *testing.T) {
	w := newWorld(t)
	w.on[w.biz]["m.a"] = true
	var fail atomic.Bool
	fail.Store(true)
	var calls atomic.Int32
	subscribe(t, w, "m.a/x", "m.a", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		calls.Add(1)
		if fail.Load() {
			return errors.New("not yet")
		}
		return nil
	}, "order.paid")
	ev, _ := w.sell(t, w.biz, "order.paid")
	d := w.dispatcher(events.Config{BaseBackoff: 10 * time.Second})

	w.dispatch(t, d)
	w.dispatch(t, d) // still inside the backoff window: no second attempt
	if calls.Load() != 1 {
		t.Fatalf("the backoff window was ignored: %d calls", calls.Load())
	}
	w.now = w.now.Add(11 * time.Second)
	fail.Store(false)
	st, _ := w.dispatch(t, d)
	status, attempts, _ := w.delivery(t, ev, "m.a/x")
	if status != "done" || attempts != 2 || st.Published != 1 || !w.published(t, ev) {
		t.Fatalf("status %s attempts %d stats %+v", status, attempts, st)
	}
}

// A resent event (an outbox row that is published again) must not run the effect twice.
func TestSubscriberIsIdempotent(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.on[w.biz]["m.a"] = true
	var calls atomic.Int32
	subscribe(t, w, "m.a/x", "m.a", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		calls.Add(1)
		return nil
	}, "order.paid")
	ev, _ := w.sell(t, w.biz, "order.paid")
	d := w.dispatcher(events.Config{})
	w.dispatch(t, d)
	if _, err := w.db.Owner.Exec(ctx, `update outbox_events set published_at = null where id = $1`, ev.ID); err != nil {
		t.Fatal(err)
	}
	w.dispatch(t, d)
	w.dispatch(t, d)
	if calls.Load() != 1 {
		t.Fatalf("the subscriber ran %d times for one event", calls.Load())
	}
	if !w.published(t, ev) {
		t.Fatal("a fully delivered event must be marked published again")
	}
}

// Two dispatchers at once (two instances) run the effect once.
func TestConcurrentDispatchersDeliverOnce(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.on[w.biz]["m.a"] = true
	var calls atomic.Int32
	subscribe(t, w, "m.a/x", "m.a", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		return nil
	}, "order.paid")
	for i := 0; i < 5; i++ {
		w.sell(t, w.biz, "order.paid")
	}
	d1, d2 := w.dispatcher(events.Config{}), w.dispatcher(events.Config{})
	done := make(chan struct{}, 2)
	for _, d := range []*events.Dispatcher{d1, d2} {
		go func() { d.Dispatch(ctx); done <- struct{}{} }()
	}
	<-done
	<-done
	w.dispatch(t, d1)
	if calls.Load() != 5 {
		t.Fatalf("5 events, %d subscriber runs", calls.Load())
	}
	if n := w.count(t, `select count(*) from outbox_events where published_at is null`); n != 0 {
		t.Fatalf("%d events left unpublished", n)
	}
}

func TestOnlyActiveModulesReceiveEvents(t *testing.T) {
	w := newWorld(t)
	w.on[w.biz]["m.a"] = true // biz has m.a, biz2 does not
	got := map[uuid.UUID]int{}
	subscribe(t, w, "m.a/x", "m.a", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		got[ev.BusinessID]++
		return nil
	}, "order.paid")
	var core atomic.Int32
	subscribe(t, w, "core/report", "", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		core.Add(1)
		return nil
	}, "order.paid")
	e1, _ := w.sell(t, w.biz, "order.paid")
	e2, _ := w.sell(t, w.biz2, "order.paid")
	st, _ := w.dispatch(t, w.dispatcher(events.Config{}))
	if got[w.biz] != 1 || got[w.biz2] != 0 {
		t.Fatalf("module deliveries per business: %v", got)
	}
	if core.Load() != 2 {
		t.Fatalf("the core subscriber must see both businesses, saw %d", core.Load())
	}
	if !w.published(t, e1) || !w.published(t, e2) || st.Published != 2 {
		t.Fatalf("both events are fully handled: %+v", st)
	}
	if n := w.count(t, `select count(*) from event_deliveries where subscriber = 'm.a/x' and business_id = $1`, w.biz2); n != 0 {
		t.Fatal("a disabled module got a delivery row")
	}
}

// Events of one business reach a subscriber in order; a failure holds back the later ones for that
// subscriber only.
func TestOrderIsKeptPerSubscriber(t *testing.T) {
	w := newWorld(t)
	w.on[w.biz]["m.a"] = true
	var seen []string
	var failFirst atomic.Bool
	failFirst.Store(true)
	subscribe(t, w, "m.a/slow", "m.a", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		if ev.Type == "order.saved_open" && failFirst.Load() {
			return errors.New("later")
		}
		seen = append(seen, "slow:"+ev.Type)
		return nil
	}, "order.saved_open", "order.paid")
	subscribe(t, w, "m.a/fast", "m.a", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		seen = append(seen, "fast:"+ev.Type)
		return nil
	}, "order.saved_open", "order.paid")

	w.sell(t, w.biz, "order.saved_open")
	w.sell(t, w.biz, "order.paid")
	d := w.dispatcher(events.Config{BaseBackoff: time.Second})
	w.dispatch(t, d)
	want := []string{"fast:order.saved_open", "fast:order.paid"}
	if fmt.Sprint(seen) != fmt.Sprint(want) {
		t.Fatalf("while slow is failing, only fast may move on: %v", seen)
	}
	failFirst.Store(false)
	w.now = w.now.Add(5 * time.Second)
	w.dispatch(t, d)
	want = append(want, "slow:order.saved_open", "slow:order.paid")
	if fmt.Sprint(seen) != fmt.Sprint(want) {
		t.Fatalf("slow must see the events in order after it recovers: %v", seen)
	}
}

func TestParkedAfterMaxAttemptsAndPanicsAreContained(t *testing.T) {
	w := newWorld(t)
	w.on[w.biz]["m.a"] = true
	subscribe(t, w, "m.a/boom", "m.a", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		panic("nil map")
	}, "order.paid")
	ev, _ := w.sell(t, w.biz, "order.paid")
	d := w.dispatcher(events.Config{MaxAttempts: 3, BaseBackoff: time.Second, MaxBackoff: time.Second})
	for i := 0; i < 3; i++ {
		w.dispatch(t, d)
		w.now = w.now.Add(2 * time.Second)
	}
	status, attempts, _ := w.delivery(t, ev, "m.a/boom")
	if status != "dead" || attempts != 3 {
		t.Fatalf("status %s attempts %d", status, attempts)
	}
	if !w.published(t, ev) {
		t.Fatal("a parked delivery must not keep the event in the outbox forever")
	}
	st, _ := w.dispatch(t, d)
	if st.Businesses != 0 {
		t.Fatalf("nothing is pending any more, scan saw %d businesses", st.Businesses)
	}
}

// An event written by a transaction that is still open holds back everything newer, so a late
// commit can never be delivered after the events that followed it.
func TestOpenTransactionHoldsBackNewerEvents(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	var seen []string
	subscribe(t, w, "core/log", "", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		seen = append(seen, ev.Type)
		return nil
	}, "order.saved_open", "order.paid")

	// tx1 starts first and commits last.
	tx1, err := w.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx1.Exec(ctx, `select set_config('app.business_id', $1, true)`, w.biz.String()); err != nil {
		t.Fatal(err)
	}
	e1, _ := events.New("order.saved_open", w.biz, map[string]any{"n": 1})
	if err := events.Publish(ctx, tx1, e1); err != nil {
		t.Fatal(err)
	}
	w.sell(t, w.biz, "order.paid") // newer, already committed

	d := w.dispatcher(events.Config{})
	d.Dispatch(ctx)
	if len(seen) != 0 {
		tx1.Rollback(ctx)
		t.Fatalf("delivered %v while an older transaction was still open", seen)
	}
	if err := tx1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	w.dispatch(t, d)
	if fmt.Sprint(seen) != "[order.saved_open order.paid]" {
		t.Fatalf("order after the late commit: %v", seen)
	}
}

// A subscriber works inside the business of the event: it cannot read another business's rows.
func TestSubscriberSeesOnlyItsBusiness(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	if _, err := w.db.Owner.Exec(ctx, `insert into change_log (business_id, entity, entity_id, op) values ($1, 'x', $2, 'upsert')`, w.biz2, uuid.New()); err != nil {
		t.Fatal(err)
	}
	var visible int
	subscribe(t, w, "core/peek", "", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		return tx.QueryRow(ctx, `select count(*) from change_log where entity = 'x'`).Scan(&visible)
	}, "order.paid")
	w.sell(t, w.biz, "order.paid")
	w.dispatch(t, w.dispatcher(events.Config{}))
	if visible != 0 {
		t.Fatalf("the subscriber of business 1 saw %d rows of business 2", visible)
	}
}

func TestPublishIsAtomicWithTheCoreTransaction(t *testing.T) {
	w := newWorld(t)
	ev, _ := events.New("order.paid", w.biz, map[string]any{"total": 1})
	err := w.run.Tx(context.Background(), w.biz, func(ctx context.Context, tx pgx.Tx) error {
		if err := events.Publish(ctx, tx, ev); err != nil {
			return err
		}
		return errors.New("core failed after publishing")
	})
	if err == nil {
		t.Fatal("expected the core error")
	}
	if n := w.count(t, `select count(*) from outbox_events`); n != 0 {
		t.Fatalf("a rolled back transaction left %d events", n)
	}
}

func TestPublishRefusesAnotherBusiness(t *testing.T) {
	w := newWorld(t)
	ev, _ := events.New("order.paid", w.biz2, map[string]any{"total": 1})
	err := w.run.Tx(context.Background(), w.biz, func(ctx context.Context, tx pgx.Tx) error {
		return events.Publish(ctx, tx, ev)
	})
	if err == nil {
		t.Fatal("row level security must refuse an event for another business")
	}
}

// One subscriber that keeps failing must not keep the others from the events behind the first page.
// Before paging, the window of Batch events never moved (the stuck events stay unpublished), so the
// core subscriber saw 3 of 6 events here.
func TestStuckSubscriberDoesNotHideLaterEventsFromOthers(t *testing.T) {
	w := newWorld(t)
	w.on[w.biz]["m.down"] = true
	var core atomic.Int32
	subscribe(t, w, "m.down/h", "m.down", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		return errors.New("down")
	}, "order.paid")
	subscribe(t, w, "core/count", "", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		core.Add(1)
		return nil
	}, "order.paid")
	var evs []events.Event
	for i := 0; i < 6; i++ {
		ev, _ := w.sell(t, w.biz, "order.paid")
		evs = append(evs, ev)
	}
	d := w.dispatcher(events.Config{Batch: 3, MaxPages: 10})
	for i := 0; i < 2; i++ {
		w.dispatch(t, d) // the clock does not move: the failing subscriber stays in backoff
	}
	if got := core.Load(); got != 6 {
		t.Fatalf("core subscriber handled %d of 6 events", got)
	}
	// The stuck subscriber was tried on the first event only: order is kept for it.
	if st, _, _ := w.delivery(t, evs[0], "m.down/h"); st != "failed" {
		t.Fatalf("first delivery of the stuck subscriber: %s", st)
	}
	if n := w.count(t, `select count(*) from event_deliveries where subscriber = 'm.down/h'`); n != 1 {
		t.Fatalf("a stuck subscriber must not skip ahead of its first event, rows: %d", n)
	}
	if w.published(t, evs[0]) {
		t.Fatal("an event a subscriber has not settled must stay unpublished")
	}
}

// A pass is bounded: with MaxPages 1 only the first page is served.
func TestPassIsBoundedByMaxPages(t *testing.T) {
	w := newWorld(t)
	var core atomic.Int32
	subscribe(t, w, "core/count", "", func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		core.Add(1)
		return nil
	}, "order.paid")
	for i := 0; i < 5; i++ {
		w.sell(t, w.biz, "order.paid")
	}
	d := w.dispatcher(events.Config{Batch: 2, MaxPages: 2})
	w.dispatch(t, d)
	if got := core.Load(); got != 4 {
		t.Fatalf("one pass serves MaxPages x Batch = 4 events, got %d", got)
	}
	w.dispatch(t, d)
	if got := core.Load(); got != 5 {
		t.Fatalf("the next pass takes the rest, got %d", got)
	}
}
