//go:build integration

package main

// insights.daily_tally end to end over real Postgres: a sale pushed by a tablet, the outbox
// dispatcher, the module's subscriber and its read path. It lives in cmd/api because only the
// composition root joins core, the module registry and the jobs runner (issue #42).

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/dailytally"
	"pos/api/internal/modules/dailytally/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

// tallyRig is the sales world plus what main wires for modules: the registry with the module, the
// switches, the dispatcher job and the module's reader. "Now" for the reader is 2 Dec 2026,
// 15:00 in Jakarta. Sales are dated early December so they lie in the past of the real clock, which
// core/sales uses to cap a closing time in the future.
type tallyRig struct {
	*salesWorld
	found *foundation
	svc   *dailytally.Service
}

var tallyNow = time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)

func newTallyRig(t *testing.T) *tallyRig {
	t.Helper()
	w := newBareSalesWorld(t)
	run := tenant.New(w.d.App)
	found, err := newFoundation(run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	svc := dailytally.NewService(run, found.Modules, platform.Business{}, func() time.Time { return tallyNow })
	return &tallyRig{salesWorld: w, found: found, svc: svc}
}

func (r *tallyRig) enable(t *testing.T, biz uuid.UUID) platformapi.BusinessModule {
	t.Helper()
	m, err := r.found.Modules.Enable(context.Background(), biz, api.Key, platformapi.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (r *tallyRig) disable(t *testing.T, biz uuid.UUID) {
	t.Helper()
	if _, err := r.found.Modules.Disable(context.Background(), biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
}

// dispatch delivers what the sales published, the way the job does every two seconds.
func (r *tallyRig) dispatch(t *testing.T) {
	t.Helper()
	settle(t, r.found, r.d.Owner, r.a.biz, r.b.biz)
}

func (r *tallyRig) day(t *testing.T, biz uuid.UUID, date string, outlet *uuid.UUID) api.Day {
	t.Helper()
	var outlets []uuid.UUID // nil: every outlet, as for an owner
	if outlet != nil {
		outlets = []uuid.UUID{*outlet}
	}
	d, err := r.svc.Day(context.Background(), biz, date, outlets)
	if err != nil {
		t.Fatalf("Day(%q): %v", date, err)
	}
	return d
}

// closedAt makes the sale close at a given time, the way a tablet that was offline reports it.
func (s *sale) closedAt(at time.Time) *sale {
	ts := at.UTC().Format(time.RFC3339Nano)
	s.order["created_at"], s.order["closed_at"] = ts, ts
	for _, p := range s.payments {
		p["created_at"] = ts
	}
	return s
}

// publishPaid writes an order.paid event the way core/sales does, for an outlet the test chooses.
func (r *tallyRig) publishPaid(t *testing.T, sh tenantShop, outlet uuid.UUID, at time.Time, payload map[string]any) {
	t.Helper()
	ev, err := events.New("order.paid", sh.biz, payload)
	if err != nil {
		t.Fatal(err)
	}
	ev.OutletID = uuid.NullUUID{UUID: outlet, Valid: true}
	ev.OccurredAt = at
	err = tenant.New(r.d.App).Tx(context.Background(), sh.biz, func(ctx context.Context, tx pgx.Tx) error { return events.Publish(ctx, tx, ev) })
	if err != nil {
		t.Fatal(err)
	}
}

func (r *tallyRig) pushSale(t *testing.T, sh tenantShop, at time.Time) *sale {
	t.Helper()
	s := sh.sale().closedAt(at)
	want(t, r.push(t, sh, sh.cashier, s), syncapi.Applied, "")
	return s
}

func at(h, m int, day int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, time.UTC) }

func TestTallyCountsSalesPerLocalHour(t *testing.T) {
	r := newTallyRig(t)
	on := r.enable(t, r.a.biz)
	if !on.Active() {
		t.Fatalf("module did not switch on: %+v", on)
	}

	// Jakarta is UTC+7: 02:10Z and 02:50Z are 09:10 and 09:50 on the 2nd; 16:30Z on the 1st is 23:30 on
	// the 1st; 17:05Z on the 1st is 00:05 on the 2nd.
	r.pushSale(t, r.a, at(2, 10, 2))
	r.pushSale(t, r.a, at(2, 50, 2))
	r.pushSale(t, r.a, at(16, 30, 1))
	r.pushSale(t, r.a, at(17, 5, 1))
	r.dispatch(t)

	today := r.day(t, r.a.biz, "", nil) // empty: today in the business zone
	if today.Date != "2026-12-02" || today.Timezone != "Asia/Jakarta" || !today.GrossOnly || today.CountSince == nil {
		t.Fatalf("day header: %+v", today)
	}
	if today.OrderCount != 3 || today.Revenue != 3*55500 || len(today.Hours) != 24 {
		t.Fatalf("today: %d sales, Rp%d, %d hours", today.OrderCount, today.Revenue, len(today.Hours))
	}
	if h := today.Hours[9]; h.OrderCount != 2 || h.Revenue != 111000 {
		t.Errorf("09:00 = %+v, want 2 sales Rp111000", h)
	}
	if h := today.Hours[0]; h.OrderCount != 1 {
		t.Errorf("00:00 = %+v, want 1 sale: it was made after midnight in Jakarta", h)
	}
	yesterday := r.day(t, r.a.biz, "2026-12-01", nil)
	if yesterday.OrderCount != 1 || yesterday.Hours[23].OrderCount != 1 {
		t.Errorf("1 Dec: %d sales, 23:00 = %+v", yesterday.OrderCount, yesterday.Hours[23])
	}

	// Delivered again, or sent again by the tablet: nothing is added twice.
	r.dispatch(t)
	r.dispatch(t)
	if again := r.day(t, r.a.biz, "", nil); again.OrderCount != 3 || again.Revenue != today.Revenue {
		t.Errorf("after more dispatches: %d sales Rp%d", again.OrderCount, again.Revenue)
	}
}

func TestTallyDoesNotCountTwiceWhenASaleIsResent(t *testing.T) {
	r := newTallyRig(t)
	r.enable(t, r.a.biz)
	s := r.a.sale().closedAt(at(3, 0, 2))
	m := uuid.New()
	want(t, r.pushRaw(t, r.a, r.a.cashier, m, s.raw()), syncapi.Applied, "")
	want(t, r.pushRaw(t, r.a, r.a.cashier, m, s.raw()), syncapi.Duplicate, "")
	want(t, r.push(t, r.a, r.a.cashier, s), syncapi.Applied, "") // same sale, new mutation: stored once, announced once
	r.dispatch(t)
	if d := r.day(t, r.a.biz, "", nil); d.OrderCount != 1 || d.Revenue != 55500 {
		t.Fatalf("a sale sent three times counted %d times, Rp%d", d.OrderCount, d.Revenue)
	}
}

func TestTallyOutletFilterAndUTCBuckets(t *testing.T) {
	r := newTallyRig(t)
	r.enable(t, r.a.biz)
	r.pushSale(t, r.a, at(3, 0, 2))
	r.publishPaid(t, r.a, r.a.otherOutlet, at(3, 30, 2), map[string]any{"order_id": uuid.New(), "total": 10000})
	r.dispatch(t)

	all := r.day(t, r.a.biz, "2026-12-02", nil)
	one := r.day(t, r.a.biz, "2026-12-02", &r.a.outlet)
	other := r.day(t, r.a.biz, "2026-12-02", &r.a.otherOutlet)
	if all.OrderCount != 2 || all.Revenue != 65500 || one.OrderCount != 1 || one.Revenue != 55500 || other.OrderCount != 1 || other.Revenue != 10000 {
		t.Fatalf("all %d/%d, outlet %d/%d, other %d/%d", all.OrderCount, all.Revenue, one.OrderCount, one.Revenue, other.OrderCount, other.Revenue)
	}
	// Stored as UTC hours: 03:00Z and 03:30Z are the same bucket.
	var rows, count int
	if err := r.d.Owner.QueryRow(context.Background(), `select count(*), coalesce(sum(order_count), 0) from insights_daily_tally where business_id = $1`, r.a.biz).Scan(&rows, &count); err != nil {
		t.Fatal(err)
	}
	if rows != 2 || count != 2 { // two outlets, one hour each
		t.Fatalf("rows %d, sales %d", rows, count)
	}
}

func TestTallyDayFollowsTheBusinessTimezone(t *testing.T) {
	r := newTallyRig(t)
	r.enable(t, r.a.biz)
	r.exec(t, r.a.biz, `update businesses set timezone = 'Asia/Jayapura' where id = $1`, r.a.biz) // UTC+9
	r.pushSale(t, r.a, at(16, 0, 1))                                                              // 01:00 on the 2nd in Jayapura, 23:00 on the 1st in Jakarta
	r.dispatch(t)
	d := r.day(t, r.a.biz, "2026-12-02", nil)
	if d.Timezone != "Asia/Jayapura" || d.OrderCount != 1 || d.Hours[1].OrderCount != 1 {
		t.Fatalf("Jayapura: %+v", d)
	}
}

func TestTallyOfOneBusinessIsInvisibleToAnother(t *testing.T) {
	r := newTallyRig(t)
	r.enable(t, r.a.biz)
	r.enable(t, r.b.biz)
	r.pushSale(t, r.a, at(3, 0, 2))
	r.pushSale(t, r.b, at(3, 0, 2))
	r.pushSale(t, r.b, at(4, 0, 2))
	r.dispatch(t)
	if a, b := r.day(t, r.a.biz, "", nil), r.day(t, r.b.biz, "", nil); a.OrderCount != 1 || b.OrderCount != 2 {
		t.Fatalf("A counts %d, B counts %d", a.OrderCount, b.OrderCount)
	}
	// An outlet of the other business is nothing to A: its rows are not visible, so it adds up to zero.
	if d := r.day(t, r.a.biz, "", &r.b.outlet); d.OrderCount != 0 {
		t.Fatalf("A saw %d sales of B's outlet", d.OrderCount)
	}
	// The table itself refuses another business's rows (row level security), not just the query.
	err := tenant.New(r.d.App).ReadTx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from insights_daily_tally where business_id = $1`, r.b.biz).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("business A read %d rows of B", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTallyOnlyCountsWhileTheModuleIsOn(t *testing.T) {
	r := newTallyRig(t)
	ctx := context.Background()

	// Never switched on: no reader, nothing counted, and the sale itself is untouched.
	r.pushSale(t, r.a, at(1, 0, 2))
	r.dispatch(t)
	if _, err := r.svc.Day(ctx, r.a.biz, "", nil); apperrCode(err) != "module_not_active" {
		t.Fatalf("module off: %v", err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from insights_daily_tally`); n != 0 {
		t.Fatalf("module never on, %d rows", n)
	}

	// On: counted. Sales made before it was switched on are not recounted.
	r.enable(t, r.a.biz)
	r.pushSale(t, r.a, at(2, 0, 2))
	r.dispatch(t)
	if d := r.day(t, r.a.biz, "", nil); d.OrderCount != 1 {
		t.Fatalf("after switching on: %d, want 1 (the earlier sale is not recounted)", d.OrderCount)
	}

	// Off: the reader refuses and nothing is counted; the data stays.
	r.disable(t, r.a.biz)
	r.pushSale(t, r.a, at(3, 0, 2))
	r.dispatch(t)
	if _, err := r.svc.Day(ctx, r.a.biz, "", nil); apperrCode(err) != "module_not_active" {
		t.Fatalf("module off again: %v", err)
	}
	if n := r.count(t, r.a.biz, `select coalesce(sum(order_count), 0) from insights_daily_tally`); n != 1 {
		t.Fatalf("data after switching off: %d sales, want 1 kept", n)
	}

	// On again: the old data is back, the sale of the off period is missing, new sales count.
	again := r.enable(t, r.a.biz)
	r.pushSale(t, r.a, at(4, 0, 2))
	r.dispatch(t)
	d := r.day(t, r.a.biz, "", nil)
	if d.OrderCount != 2 || d.Hours[9].OrderCount != 1 || d.Hours[11].OrderCount != 1 || d.Hours[10].OrderCount != 0 {
		t.Fatalf("after switching on again: %d sales, hours 9/10/11 = %d/%d/%d", d.OrderCount, d.Hours[9].OrderCount, d.Hours[10].OrderCount, d.Hours[11].OrderCount)
	}
	if d.CountSince == nil || again.EnabledAt == nil || !d.CountSince.Equal(*again.EnabledAt) {
		t.Fatalf("counting since %v, want the last switch on %v", d.CountSince, again.EnabledAt)
	}
}

// The core must not care about the module: a sale is stored and answered whatever the subscriber does.
func TestSaleSurvivesAFailingSubscriber(t *testing.T) {
	r := newTallyRig(t)
	r.enable(t, r.a.biz)

	good := r.pushSale(t, r.a, at(2, 0, 2))
	r.publishPaid(t, r.a, r.a.outlet, at(2, 5, 2), map[string]any{"order_id": uuid.New()}) // no total: the subscriber fails
	r.dispatch(t)

	if o, l, p, e1, _ := r.rows(t, r.a); o != 1 || l != 2 || p != 1 || e1 != 2 {
		t.Fatalf("core rows after the failure: %d orders %d lines %d payments %d order.paid", o, l, p, e1)
	}
	if st := r.count(t, r.a.biz, `select count(*) from orders where id = $1 and status = 'paid'`, good.id()); st != 1 {
		t.Fatalf("the sale is gone")
	}
	if d := r.day(t, r.a.biz, "", nil); d.OrderCount != 1 {
		t.Fatalf("the good sale counted %d times", d.OrderCount)
	}
	if n := r.count(t, r.a.biz, `select count(*) from event_deliveries where status = 'failed'`); n != 1 {
		t.Fatalf("failed deliveries: %d, want the one broken event", n)
	}
	// The next sale is still accepted while the broken event waits for its retry.
	want(t, r.push(t, r.a, r.a.cashier, r.a.sale().closedAt(at(3, 0, 2))), syncapi.Applied, "")
}

func TestTallyRefusesANonDate(t *testing.T) {
	r := newTallyRig(t)
	r.enable(t, r.a.biz)
	if _, err := r.svc.Day(context.Background(), r.a.biz, "kemarin", nil); kindOf(err) != apperr.KindBadRequest {
		t.Fatalf("a non-date: %v", err)
	}
}

func apperrCode(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code()
	}
	return ""
}

func kindOf(err error) apperr.Kind {
	if e, ok := apperr.As(err); ok {
		return e.Kind()
	}
	return apperr.KindInternal
}
