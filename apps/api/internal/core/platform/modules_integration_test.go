//go:build integration

package platform_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/platform"
	"pos/api/internal/core/platform/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/ext"
	"pos/api/internal/platform/modules"
	"pos/api/internal/platform/tenant"
)

var t0 = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

type world struct {
	db   *dbtest.DB
	run  *tenant.Runner
	bus  *events.Bus
	reg  *modules.Registry
	svc  *platform.Modules
	disp *events.Dispatcher
	now  time.Time
	biz  uuid.UUID
	biz2 uuid.UUID
}

// newWorld registers two modules the way the server does: fnb.tables (30-day trial) and
// fnb.kds, which depends on it.
func newWorld(t *testing.T, tablesHandler events.Handler) *world {
	t.Helper()
	ctx := context.Background()
	d := dbtest.New(t)
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	w := &world{db: d, run: tenant.New(d.App), bus: events.NewBus(), now: t0}
	for _, b := range []*uuid.UUID{&w.biz, &w.biz2} {
		*b = uuid.New()
		if err := g.Seed(ctx, d.Owner, *b); err != nil {
			t.Fatal(err)
		}
	}
	for _, tb := range []string{"event_deliveries", "outbox_events", "change_log", "business_modules"} {
		if _, err := d.Owner.Exec(ctx, "delete from "+tb); err != nil {
			t.Fatal(err)
		}
	}
	w.reg = modules.NewRegistry(w.bus, ext.NewValidator())
	if tablesHandler == nil {
		tablesHandler = func(context.Context, pgx.Tx, events.Event) error { return nil }
	}
	must := func(m modules.Module) {
		if err := w.reg.Register(m); err != nil {
			t.Fatal(err)
		}
	}
	must(modules.Module{
		Manifest:      modules.Manifest{Key: "fnb.tables", Name: "Meja", Version: 1, TrialDays: 30, Subscribes: []string{"order.saved_open"}},
		Subscriptions: []modules.Subscription{{Name: "occupy", Types: []string{"order.saved_open"}, Handle: tablesHandler}},
	})
	must(modules.Module{Manifest: modules.Manifest{Key: "fnb.kds", Name: "KDS", Version: 1, DependsOn: []string{"fnb.tables"}}})
	w.svc = platform.New(w.run, w.reg, func() time.Time { return w.now })
	w.disp = events.NewDispatcher(w.run, w.bus, w.svc.ActiveKeys, events.Config{Now: func() time.Time { return w.now }})
	return w
}

func (w *world) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := w.db.Owner.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// dispatch waits until every event is past the server-wide horizon (other test packages run
// transactions against the same Postgres), then runs one pass.
func (w *world) dispatch(t *testing.T) events.Stats {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for w.count(t, `select count(*) from outbox_events where published_at is null and tx_id >= pg_snapshot_xmin(pg_current_snapshot())`) > 0 {
		if time.Now().After(deadline) {
			t.Fatal("events stayed behind the horizon for 20 s")
		}
		time.Sleep(20 * time.Millisecond)
	}
	st, err := w.disp.Dispatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func code(err error) string {
	var c apperr.Coded
	if errors.As(err, &c) {
		return c.Code()
	}
	return ""
}

func (w *world) enable(t *testing.T, biz uuid.UUID, key string) api.BusinessModule {
	t.Helper()
	m, err := w.svc.Enable(context.Background(), biz, key, api.Actor{})
	if err != nil {
		t.Fatalf("enable %s: %v", key, err)
	}
	return m
}

func TestFirstEnableStartsTrialAndAnnouncesEverywhere(t *testing.T) {
	w := newWorld(t, nil)
	m := w.enable(t, w.biz, "fnb.tables")
	if m.Status != api.StatusTrial || m.TrialEndsAt == nil || !m.TrialEndsAt.Equal(t0.AddDate(0, 0, 30)) {
		t.Fatalf("got %+v", m)
	}
	if !m.Active() {
		t.Fatal("a trial runs")
	}
	// Same transaction: event, change_log row for devices and audit entry.
	if n := w.count(t, `select count(*) from outbox_events where business_id=$1 and type='module.enabled' and payload->>'module_key'='fnb.tables'`, w.biz); n != 1 {
		t.Fatalf("outbox events %d", n)
	}
	id := platform.ChangeEntityID(w.biz, "fnb.tables")
	if n := w.count(t, `select count(*) from change_log where business_id=$1 and entity='business_module' and entity_id=$2 and op='upsert'`, w.biz, id); n != 1 {
		t.Fatalf("change_log rows %d", n)
	}
	if n := w.count(t, `select count(*) from audit_log where business_id=$1 and action='module.enabled'`, w.biz); n != 1 {
		t.Fatalf("audit rows %d", n)
	}
}

func TestEnableIsIdempotent(t *testing.T) {
	w := newWorld(t, nil)
	w.enable(t, w.biz, "fnb.tables")
	w.enable(t, w.biz, "fnb.tables")
	if n := w.count(t, `select count(*) from outbox_events where business_id=$1`, w.biz); n != 1 {
		t.Fatalf("a second enable must publish nothing, got %d events", n)
	}
	if n := w.count(t, `select count(*) from change_log where business_id=$1`, w.biz); n != 1 {
		t.Fatalf("change_log rows %d", n)
	}
}

func TestDependenciesAreEnforced(t *testing.T) {
	w := newWorld(t, nil)
	ctx := context.Background()
	if _, err := w.svc.Enable(ctx, w.biz, "fnb.kds", api.Actor{}); code(err) != "module_dependency_missing" {
		t.Fatalf("enable without prerequisite: %v", err)
	}
	if n := w.count(t, `select count(*) from business_modules`); n != 0 {
		t.Fatal("a refused enable left a row")
	}
	w.enable(t, w.biz, "fnb.tables")
	w.enable(t, w.biz, "fnb.kds")
	if _, err := w.svc.Disable(ctx, w.biz, "fnb.tables", api.Actor{}); code(err) != "module_has_dependents" {
		t.Fatalf("disable with a dependent: %v", err)
	}
	if _, err := w.svc.Disable(ctx, w.biz, "fnb.kds", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Disable(ctx, w.biz, "fnb.tables", api.Actor{}); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownModule(t *testing.T) {
	w := newWorld(t, nil)
	ctx := context.Background()
	if _, err := w.svc.Enable(ctx, w.biz, "nope.nothing", api.Actor{}); code(err) != "module_unknown" {
		t.Fatalf("enable: %v", err)
	}
	if _, err := w.svc.Disable(ctx, w.biz, "nope.nothing", api.Actor{}); code(err) != "module_unknown" {
		t.Fatalf("disable: %v", err)
	}
}

func TestDisableKeepsRowAndEnableAgainAfterTheTrialIsActive(t *testing.T) {
	w := newWorld(t, nil)
	ctx := context.Background()
	w.enable(t, w.biz, "fnb.tables")
	d, err := w.svc.Disable(ctx, w.biz, "fnb.tables", api.Actor{})
	if err != nil || d.Status != api.StatusDisabled || d.DisabledAt == nil {
		t.Fatalf("disable: %+v %v", d, err)
	}
	if n := w.count(t, `select count(*) from outbox_events where business_id=$1 and type='module.disabled'`, w.biz); n != 1 {
		t.Fatalf("disabled events %d", n)
	}
	again, _ := w.svc.Disable(ctx, w.biz, "fnb.tables", api.Actor{})
	if again.Status != api.StatusDisabled || w.count(t, `select count(*) from outbox_events where type='module.disabled'`) != 1 {
		t.Fatal("disabling twice must publish nothing")
	}
	// Back on while the trial still runs: still the trial, same end date, not a free permanent activation.
	m := w.enable(t, w.biz, "fnb.tables")
	if m.Status != api.StatusTrial || m.TrialEndsAt == nil || !m.TrialEndsAt.Equal(t0.AddDate(0, 0, 30)) {
		t.Fatalf("switching on again during the trial must keep it, got %s ends %v", m.Status, m.TrialEndsAt)
	}
	// Off, then on after the trial ended: a plain activation (only the first enable is a trial).
	if _, err := w.svc.Disable(ctx, w.biz, "fnb.tables", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	w.now = t0.AddDate(0, 0, 31)
	m = w.enable(t, w.biz, "fnb.tables")
	if m.Status != api.StatusActive {
		t.Fatalf("only the first enable is a trial, got %s", m.Status)
	}
}

func TestTrialExpiryCountsAsDisabled(t *testing.T) {
	w := newWorld(t, nil)
	ctx := context.Background()
	w.enable(t, w.biz, "fnb.tables")
	read := func() map[string]bool {
		var keys map[string]bool
		err := w.run.ReadTx(ctx, w.biz, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			keys, err = w.svc.ActiveKeys(tenant.WithBusiness(ctx, w.biz), tx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return keys
	}
	if !read()["fnb.tables"] {
		t.Fatal("trial should be active")
	}
	w.now = t0.AddDate(0, 0, 31)
	if read()["fnb.tables"] {
		t.Fatal("an expired trial must not run")
	}
	list, err := w.svc.List(ctx, w.biz)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		if m.Key == "fnb.tables" && m.Status != api.StatusDisabled {
			t.Fatalf("list reports %s", m.Status)
		}
	}
}

func TestListCoversEveryRegisteredModule(t *testing.T) {
	w := newWorld(t, nil)
	w.enable(t, w.biz, "fnb.tables")
	list, err := w.svc.List(context.Background(), w.biz)
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%d %s %s %s %s", len(list), list[0].Key, list[0].Status, list[1].Key, list[1].Status)
	if got != "2 fnb.tables trial fnb.kds disabled" {
		t.Fatal(got)
	}
}

func TestBusinessesAreIsolated(t *testing.T) {
	w := newWorld(t, nil)
	ctx := context.Background()
	w.enable(t, w.biz, "fnb.tables")
	list, err := w.svc.List(ctx, w.biz2)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		if m.Active() {
			t.Fatalf("business 2 sees %s of business 1", m.Key)
		}
	}
	if n := w.count(t, `select count(*) from business_modules where business_id=$1`, w.biz2); n != 0 {
		t.Fatal("business 2 got a row")
	}
	// ActiveKeys needs the business in the context; without it nothing is answered.
	err = w.run.ReadTx(ctx, w.biz2, func(ctx context.Context, tx pgx.Tx) error {
		_, err := w.svc.ActiveKeys(ctx, tx)
		return err
	})
	if !errors.Is(err, tenant.ErrMissingBusiness) {
		t.Fatalf("got %v", err)
	}
}

// Acceptance (#18), end to end: the module reacts to a core event only while it is on, a failing
// module never undoes the core change, and the event waits for it.
func TestModuleFailureDoesNotUndoCoreAndStopsAfterDisable(t *testing.T) {
	ctx := context.Background()
	var calls int
	var failing = true
	w := newWorld(t, func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		calls++
		if failing {
			return errors.New("tables service down")
		}
		return nil
	})
	w.enable(t, w.biz, "fnb.tables")
	w.dispatch(t) // delivers module.enabled; the module does not subscribe to it
	calls = 0

	sell := func() events.Event {
		ev, _ := events.New("order.saved_open", w.biz, map[string]any{"total": 1})
		row := uuid.New()
		err := w.run.Tx(ctx, w.biz, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `insert into change_log (business_id, entity, entity_id, op) values ($1,'order',$2,'upsert')`, w.biz, row); err != nil {
				return err
			}
			return events.Publish(ctx, tx, ev)
		})
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	ev := sell()
	if st := w.dispatch(t); st.Failed != 1 || calls != 1 {
		t.Fatalf("stats %+v calls %d", st, calls)
	}
	if n := w.count(t, `select count(*) from change_log where business_id=$1 and entity='order'`, w.biz); n != 1 {
		t.Fatal("the sale was lost because a module failed")
	}
	// Module recovers, backoff passes: the same event is delivered.
	failing = false
	w.now = w.now.Add(time.Hour)
	if st := w.dispatch(t); st.Failed != 0 || calls != 2 {
		t.Fatalf("stats %+v calls %d", st, calls)
	}
	if n := w.count(t, `select count(*) from outbox_events where id=$1 and published_at is not null`, ev.ID); n != 1 {
		t.Fatal("event should be settled")
	}

	// Switched off: later events are not offered to the module.
	if _, err := w.svc.Disable(ctx, w.biz, "fnb.tables", api.Actor{}); err != nil {
		t.Fatal(err)
	}
	sell()
	w.dispatch(t)
	if calls != 2 {
		t.Fatalf("a disabled module received an event (%d calls)", calls)
	}
	// The business that never switched it on is untouched too.
	if n := w.count(t, `select count(*) from event_deliveries where business_id=$1`, w.biz2); n != 0 {
		t.Fatal("deliveries leaked to business 2")
	}
}

func TestEventPayloadOfSwitch(t *testing.T) {
	w := newWorld(t, nil)
	w.enable(t, w.biz, "fnb.tables")
	var raw []byte
	if err := w.db.Owner.QueryRow(context.Background(), `select payload from outbox_events where business_id=$1`, w.biz).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var p map[string]string
	if err := json.Unmarshal(raw, &p); err != nil || p["module_key"] != "fnb.tables" || p["status"] != "trial" {
		t.Fatalf("payload %s %v", raw, err)
	}
}
