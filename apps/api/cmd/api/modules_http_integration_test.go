//go:build integration

package main

// The module switches and the daily tally over HTTP: the real auth guard, permissions per role,
// the contract's error codes, over real Postgres (issue #42).

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/dailytally/api"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

func TestModulesAndDailyTallyOverHTTP(t *testing.T) {
	w := newCatalogWorld(t)
	owner := w.newBrowser(t)
	w.member(t, w.biz, owner.signUp("081111111111", "rahasia-owner"), "owner")
	cashier := w.newBrowser(t)
	w.member(t, w.biz, cashier.signUp("082222222222", "rahasia-kasir"), "cashier")
	outsider := w.newBrowser(t)
	w.member(t, w.other, outsider.signUp("083333333333", "rahasia-luar"), "owner")
	biz := w.biz.String()
	before := w.countRows(t, `select count(*) from business_modules`) // the world seeds a row per table
	get := func(b *browser, path string) (int, map[string]any) {
		r, o := b.send("GET", path, "", "X-Business-Id", biz)
		return r.StatusCode, o
	}
	post := func(b *browser, path string) (int, map[string]any) {
		r, o := b.send("POST", path, "", "X-Business-Id", biz, "X-CSRF-Token", b.csrf)
		return r.StatusCode, o
	}

	t.Run("the list shows the module, off, to any member", func(t *testing.T) {
		for _, b := range []*browser{owner, cashier} {
			code, o := get(b, "/v1/modules")
			items, _ := o["items"].([]any)
			if code != 200 || len(items) == 0 {
				t.Fatalf("list: %d %v", code, o)
			}
			// Every compiled-in module is listed, off for a business that never switched one on.
			var m map[string]any
			for _, it := range items {
				row := it.(map[string]any)
				if row["status"] != "disabled" || row["name"] == "" {
					t.Fatalf("module: %v", row)
				}
				if row["key"] == api.Key {
					m = row
				}
			}
			if m == nil {
				t.Fatalf("the tally module is not listed: %v", items)
			}
		}
	})

	t.Run("the tally is refused while the module is off", func(t *testing.T) {
		code, o := get(owner, "/v1/insights/daily-tally")
		if code != 409 || o["code"] != "module_not_active" {
			t.Fatalf("%d %v", code, o)
		}
	})

	t.Run("only module.manage switches it", func(t *testing.T) {
		if code, o := post(cashier, "/v1/modules/"+api.Key+"/enable"); code != 403 {
			t.Fatalf("a cashier switched a module: %d %v", code, o)
		}
		if code, o := post(outsider, "/v1/modules/"+api.Key+"/enable"); code != 403 { // not a member of this business
			t.Fatalf("a stranger switched a module: %d %v", code, o)
		}
		if code, o := post(owner, "/v1/modules/nope.nothing/enable"); code != 404 || o["code"] != "module_unknown" {
			t.Fatalf("unknown module: %d %v", code, o)
		}
		if n := w.countRows(t, `select count(*) from business_modules`); n != before {
			t.Fatalf("a refused call left %d rows, had %d", n, before)
		}
	})

	t.Run("the owner switches it on, twice", func(t *testing.T) {
		for i := 0; i < 2; i++ { // the second call changes nothing
			code, o := post(owner, "/v1/modules/"+api.Key+"/enable")
			if code != 200 || o["status"] != "active" || o["enabled_at"] == nil || o["name"] == "" {
				t.Fatalf("enable #%d: %d %v", i+1, code, o)
			}
		}
		if n := w.countRows(t, `select count(*) from outbox_events where type = 'module.enabled'`); n != 1 {
			t.Fatalf("module.enabled published %d times", n)
		}
		if n := w.countRows(t, `select count(*) from audit_log where action = 'module.enabled' and actor_membership_id is not null`); n != 1 {
			t.Fatalf("audit rows naming the owner: %d", n)
		}
	})

	t.Run("sales appear on the card, for who may read reports", func(t *testing.T) {
		outlet := w.outlet(t, w.biz)
		w.paid(t, outlet, time.Now().UTC().Add(-time.Hour), 55500)
		w.paid(t, outlet, time.Now().UTC().Add(-time.Hour), 20000)
		settle(t, w.found, w.d.Owner, w.biz, w.other)
		// The date the reader chooses for "today" is the fake clock of the world, which is now.
		date := w.clk.t.In(mustLoad(t, "Asia/Jakarta")).Format("2006-01-02")
		code, o := get(owner, "/v1/insights/daily-tally?date="+date)
		if code != 200 || o["gross_only"] != true || o["timezone"] != "Asia/Jakarta" || len(o["hours"].([]any)) != 24 {
			t.Fatalf("tally: %d %v", code, o)
		}
		if o["order_count"] != float64(2) || o["revenue"] != float64(75500) || o["counting_since"] == nil {
			t.Fatalf("figures: %v", o)
		}
		// A cashier has no report.view; a bad date and a bad outlet id are the caller's mistake.
		if code, _ := get(cashier, "/v1/insights/daily-tally"); code != 403 {
			t.Fatalf("cashier read the tally: %d", code)
		}
		if code, _ := get(owner, "/v1/insights/daily-tally?date=kemarin"); code != 400 && code != 422 {
			t.Fatalf("bad date: %d", code)
		}
		code, o = get(owner, "/v1/insights/daily-tally?date="+date+"&outlet_id="+uuid.NewString())
		if code != 200 || o["order_count"] != float64(0) {
			t.Fatalf("another outlet: %d %v", code, o)
		}
		// The other business sees none of it.
		r, o := outsider.send("GET", "/v1/insights/daily-tally?date="+date, "", "X-Business-Id", w.other.String())
		if r.StatusCode != 409 || o["code"] != "module_not_active" {
			t.Fatalf("outsider: %d %v", r.StatusCode, o)
		}
	})

	t.Run("switching off refuses the card and keeps the data", func(t *testing.T) {
		if code, o := post(owner, "/v1/modules/"+api.Key+"/disable"); code != 200 || o["status"] != "disabled" {
			t.Fatalf("disable: %d %v", code, o)
		}
		if code, o := get(owner, "/v1/insights/daily-tally"); code != 409 || o["code"] != "module_not_active" {
			t.Fatalf("after disable: %d %v", code, o)
		}
		if n := w.countRows(t, `select coalesce(sum(order_count), 0) from insights_daily_tally`); n != 2 {
			t.Fatalf("data after disable: %d sales, want 2", n)
		}
	})
}

// paid publishes order.paid the way core/sales does.
func (w *authWorld) paid(t *testing.T, outlet uuid.UUID, at time.Time, total int64) {
	t.Helper()
	ev, err := events.New("order.paid", w.biz, map[string]any{"order_id": uuid.New(), "total": total})
	if err != nil {
		t.Fatal(err)
	}
	ev.OutletID, ev.OccurredAt = uuid.NullUUID{UUID: outlet, Valid: true}, at
	err = tenant.New(w.d.App).Tx(context.Background(), w.biz, func(ctx context.Context, tx pgx.Tx) error { return events.Publish(ctx, tx, ev) })
	if err != nil {
		t.Fatal(err)
	}
}

func (w *authWorld) countRows(t *testing.T, q string) (n int) {
	t.Helper()
	ctx := context.Background()
	tx, err := w.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", w.biz.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, q).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func mustLoad(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
