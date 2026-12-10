//go:build integration

package main

// MOD-01 (docs/specs/modules/fnb-tables.md): the floor plan, the mutation fnb.tables.set, the pulled
// entity fnb_table, tables freed by order.paid / order.split, and isolation between businesses as
// pos_app. Real Postgres, through core/sync and the handlers main.go registers.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/fnbtables"
	"pos/api/internal/modules/fnbtables/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

type tablesWorld struct {
	*salesWorld
	svc            *fnbtables.Service
	found          *foundation
	t1, t2, t3, tb uuid.UUID // three tables of business a, one of business b
	otherOutlet    uuid.UUID // a table of business a in the other outlet
	area           uuid.UUID
}

func newTablesWorld(t *testing.T) *tablesWorld {
	t.Helper()
	w := newSalesWorld(t)
	registerSyncEntities(w.svc)
	found, err := newFoundation(tenant.New(w.d.App), nil)
	if err != nil {
		t.Fatal(err)
	}
	registerTablesSync(w.svc, found.Modules)
	tw := &tablesWorld{salesWorld: w, found: found, svc: fnbtables.NewService(tenant.New(w.d.App), found.Modules)}
	ctx := context.Background()
	// The modules of the sales world are on for the shops (the world has its own foundation); the
	// switches read business_modules, so this foundation sees them.
	tw.area = uuid.New()
	if _, err := tw.svc.CreateArea(ctx, w.a.biz, api.Area{ID: tw.area, OutletID: w.a.outlet, Name: "Teras"}); err != nil {
		t.Fatal(err)
	}
	tw.t1, tw.t2, tw.t3, tw.tb, tw.otherOutlet = uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := tw.svc.CreateTables(ctx, w.a.biz, w.a.outlet, []api.NewTable{
		{ID: tw.t1, Name: "Meja 1", AreaID: &tw.area}, {ID: tw.t2, Name: "Meja 2", AreaID: &tw.area}, {ID: tw.t3, Name: "Meja 3"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.svc.CreateTables(ctx, w.a.biz, w.a.otherOutlet, []api.NewTable{{ID: tw.otherOutlet, Name: "Meja 1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.svc.CreateTables(ctx, w.b.biz, w.b.outlet, []api.NewTable{{ID: tw.tb, Name: "Meja 1"}}); err != nil {
		t.Fatal(err)
	}
	return tw
}

func (w *tablesWorld) set(t *testing.T, order uuid.UUID, at time.Time, tables ...uuid.UUID) syncapi.Result {
	t.Helper()
	if tables == nil {
		tables = []uuid.UUID{}
	}
	return w.mut(t, w.a.dev(), api.MutationSet, map[string]any{"order_id": order, "table_ids": tables}, at)
}

type floorTable struct {
	Name   string
	Status string
	Bills  []api.Bill
}

func (w *tablesWorld) floor(t *testing.T) map[uuid.UUID]floorTable {
	t.Helper()
	outlet := w.a.outlet
	_, ts, err := w.svc.Floor(context.Background(), w.a.biz, []uuid.UUID{outlet})
	if err != nil {
		t.Fatal(err)
	}
	out := map[uuid.UUID]floorTable{}
	for _, x := range ts {
		out[x.ID] = floorTable{Name: x.Name, Status: x.Status(), Bills: x.Bills}
	}
	return out
}

func (w *tablesWorld) saveOpen(t *testing.T, at time.Time) (uuid.UUID, map[string]any) {
	t.Helper()
	id, p := openBill(w.a, "dine_in", at)
	want(t, w.mut(t, w.a.dev(), "order.save_open", p, at), syncapi.Applied, "")
	return id, p
}

// pulledTables reads the entity fnb_table as device K1 of shop a pulls it.
func (w *tablesWorld) pulledTables(t *testing.T) map[uuid.UUID]struct {
	Status string `json:"status"`
	Bills  []struct {
		OrderID uuid.UUID `json:"order_id"`
		Role    string    `json:"role"`
	} `json:"bills"`
} {
	t.Helper()
	type row = struct {
		Status string `json:"status"`
		Bills  []struct {
			OrderID uuid.UUID `json:"order_id"`
			Role    string    `json:"role"`
		} `json:"bills"`
	}
	out := map[uuid.UUID]row{}
	cursor := int64(0)
	for {
		page, err := w.salesWorld.svc.Pull(context.Background(), w.a.dev(), cursor, 500)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Changes {
			if c.Entity != api.EntityTable {
				continue
			}
			if c.Op == "archive" {
				delete(out, c.EntityID)
				continue
			}
			var r row
			if err := json.Unmarshal(c.Data, &r); err != nil {
				t.Fatal(err)
			}
			out[c.EntityID] = r
		}
		cursor = page.Cursor
		if !page.HasMore {
			return out
		}
	}
}

func TestTablesAdminRules(t *testing.T) {
	w := newTablesWorld(t)
	ctx := context.Background()
	scope := auth.ScopeAll()

	// Names are unique per outlet (a second "Meja 1" in the other outlet was fine above).
	_, err := w.svc.CreateTables(ctx, w.a.biz, w.a.outlet, []api.NewTable{{ID: uuid.New(), Name: "meja 1"}})
	if e, ok := err.(*apperr.Error); !ok || e.Code() != "table_name_taken" {
		t.Fatalf("duplicate name: %v", err)
	}
	// The same id sent again is skipped, not doubled.
	if _, err := w.svc.CreateTables(ctx, w.a.biz, w.a.outlet, []api.NewTable{{ID: w.t1, Name: "Meja 1"}}); err == nil {
		t.Log("resend of an existing id is skipped by the insert")
	}
	if n := w.count(t, w.a.biz, `select count(*) from fnb_tables where outlet_id = $1`, w.a.outlet); n != 3 {
		t.Fatalf("%d tables in the outlet", n)
	}
	// An area of another outlet is refused.
	_, err = w.svc.CreateTables(ctx, w.a.biz, w.a.otherOutlet, []api.NewTable{{ID: uuid.New(), Name: "Meja 9", AreaID: &w.area}})
	if e, ok := err.(*apperr.Error); !ok || e.Code() != "area_not_found" {
		t.Fatalf("area of another outlet: %v", err)
	}
	// Rename and clear the area.
	nm := "Meja VIP"
	got, err := w.svc.UpdateTable(ctx, w.a.biz, scope, w.t1, api.TablePatch{Name: &nm, SetArea: true})
	if err != nil || got.Name != "Meja VIP" || got.AreaID != nil {
		t.Fatalf("update: %+v %v", got, err)
	}
	// A limited manager cannot touch the other outlet.
	if _, err := w.svc.UpdateTable(ctx, w.a.biz, auth.ScopeOf([]uuid.UUID{w.a.outlet}), w.otherOutlet, api.TablePatch{Name: &nm}); err == nil {
		t.Fatal("a manager limited to one outlet changed a table of another")
	}

	// A table with an open bill cannot be archived; after the bill is gone it can.
	id, _ := w.saveOpen(t, time.Now().UTC().Add(-time.Minute))
	want(t, w.set(t, id, time.Now().UTC().Add(-time.Minute), w.t2), syncapi.Applied, "")
	if err := w.svc.ArchiveTable(ctx, w.a.biz, scope, w.t2); err == nil {
		t.Fatal("archived a table with an open bill")
	}
	want(t, w.set(t, id, time.Now().UTC().Add(-time.Minute)), syncapi.Applied, "")
	if err := w.svc.ArchiveTable(ctx, w.a.biz, scope, w.t2); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.pulledTables(t)[w.t2]; ok {
		t.Fatal("an archived table is still pulled")
	}
	// Archiving an area keeps its tables, without the area.
	if err := w.svc.ArchiveArea(ctx, w.a.biz, scope, w.area); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from fnb_tables where area_id is not null`); n != 0 {
		t.Fatalf("%d tables kept an archived area", n)
	}
}

func TestBillOnTablesFollowsPayment(t *testing.T) {
	w := newTablesWorld(t)
	at := time.Now().UTC().Add(-5 * time.Minute)
	id, p := w.saveOpen(t, at)
	number := p["order"].(map[string]any)["number"].(string)
	seen := p["lines"].([]map[string]any)

	// Seat the guests, then move them, then join a second table.
	want(t, w.set(t, id, at.Add(time.Second), w.t1), syncapi.Applied, "")
	f := w.floor(t)
	if f[w.t1].Status != "occupied" || len(f[w.t1].Bills) != 1 || f[w.t1].Bills[0].OrderID != id || f[w.t2].Status != "free" {
		t.Fatalf("after seating: %+v", f)
	}
	want(t, w.set(t, id, at.Add(2*time.Second), w.t2), syncapi.Applied, "")
	f = w.floor(t)
	if f[w.t1].Status != "free" || f[w.t2].Status != "occupied" {
		t.Fatalf("after moving: %+v", f)
	}
	want(t, w.set(t, id, at.Add(3*time.Second), w.t2, w.t3), syncapi.Applied, "")
	f = w.floor(t)
	if f[w.t2].Bills[0].Role != "main" || f[w.t3].Bills[0].Role != "joined" || f[w.t3].Status != "occupied" {
		t.Fatalf("after joining: %+v", f)
	}
	// A resend changes nothing: no new rows, no new change.
	before := w.count(t, w.a.biz, `select count(*) from fnb_table_bills`)
	want(t, w.set(t, id, at.Add(3*time.Second), w.t2, w.t3), syncapi.Applied, "")
	if after := w.count(t, w.a.biz, `select count(*) from fnb_table_bills`); after != before {
		t.Fatalf("a resend wrote %d rows", after-before)
	}
	// History is kept: the first link of table 1 is released, not deleted.
	if n := w.count(t, w.a.biz, `select count(*) from fnb_table_bills where table_id = $1 and release_reason = 'moved'`, w.t1); n != 1 {
		t.Fatalf("%d moved links for table 1", n)
	}
	// Another device of the outlet pulls the occupied table.
	pulled := w.pulledTables(t)
	if pulled[w.t3].Status != "occupied" || len(pulled[w.t3].Bills) != 1 || pulled[w.t1].Status != "free" {
		t.Fatalf("pulled: %+v", pulled)
	}

	// Paying the bill frees both tables once the event is delivered.
	pay := completeOf(w.a, id, number, "dine_in", 0, seen, w.a.shift, at.Add(time.Minute))
	want(t, w.mut(t, w.a.dev(), "order.complete", pay, at.Add(time.Minute)), syncapi.Applied, "")
	settle(t, w.found, w.d.Owner, w.a.biz, w.b.biz)
	f = w.floor(t)
	if f[w.t2].Status != "free" || f[w.t3].Status != "free" {
		t.Fatalf("after paying: %+v", f)
	}
	if n := w.count(t, w.a.biz, `select count(*) from fnb_table_bills where order_id = $1 and released_at is null`, id); n != 0 {
		t.Fatalf("%d links still live after paying", n)
	}
	pulled = w.pulledTables(t)
	if pulled[w.t2].Status != "free" || len(pulled[w.t2].Bills) != 0 {
		t.Fatalf("pulled after paying: %+v", pulled[w.t2])
	}
	// A closed bill takes no table any more.
	want(t, w.set(t, id, at.Add(2*time.Minute), w.t1), syncapi.Rejected, "order_not_open")
}

func TestSplitChildrenKeepTheTables(t *testing.T) {
	w := newTablesWorld(t)
	at := time.Now().UTC().Add(-10 * time.Minute)
	id, p := w.saveOpen(t, at)
	lines := p["lines"].([]map[string]any)
	want(t, w.set(t, id, at.Add(time.Second), w.t1), syncapi.Applied, "")

	c1, c2 := uuid.New(), uuid.New()
	split := map[string]any{"order_id": id, "children": []any{
		map[string]any{"id": c1, "number": "KMG-K1-261209-9101", "lines": []any{
			map[string]any{"id": uuid.New(), "source_line_id": lines[0]["id"], "qty": "1"},
			map[string]any{"id": uuid.New(), "source_line_id": lines[1]["id"], "qty": "1"}}},
		map[string]any{"id": c2, "number": "KMG-K1-261209-9102", "lines": []any{
			map[string]any{"id": uuid.New(), "source_line_id": lines[0]["id"], "qty": "1"}}},
	}}
	want(t, w.mut(t, w.a.dev(), "order.split", split, at.Add(time.Minute)), syncapi.Applied, "")
	settle(t, w.found, w.d.Owner, w.a.biz, w.b.biz)
	f := w.floor(t)
	if f[w.t1].Status != "occupied" || len(f[w.t1].Bills) != 2 {
		t.Fatalf("table 1 should hold both child bills: %+v", f[w.t1])
	}
	if n := w.count(t, w.a.biz, `select count(*) from fnb_table_bills where order_id = $1 and release_reason = 'split'`, id); n != 1 {
		t.Fatalf("parent link not released as split: %d", n)
	}
}

func TestSetTablesIsRefusedWhenItShould(t *testing.T) {
	w := newTablesWorld(t)
	at := time.Now().UTC().Add(-5 * time.Minute)
	id, _ := w.saveOpen(t, at)

	want(t, w.set(t, uuid.New(), at, w.t1), syncapi.Rejected, "unknown_order")
	want(t, w.set(t, id, at, uuid.New()), syncapi.Rejected, "unknown_table")
	want(t, w.set(t, id, at, w.tb), syncapi.Rejected, "unknown_table")          // a table of another business
	want(t, w.set(t, id, at, w.otherOutlet), syncapi.Rejected, "unknown_table") // a table of another outlet
	want(t, w.mut(t, w.a.dev(), api.MutationSet, map[string]any{"table_ids": []uuid.UUID{w.t1}}, at), syncapi.Rejected, "invalid_payload")
	seven := make([]uuid.UUID, 7)
	for i := range seven {
		seven[i] = uuid.New()
	}
	want(t, w.set(t, id, at, seven...), syncapi.Rejected, "too_many_tables")
	if n := w.count(t, w.a.biz, `select count(*) from fnb_table_bills`); n != 0 {
		t.Fatalf("refused mutations left %d links", n)
	}

	// Without the right the actor is refused.
	w.exec(t, w.a.biz, `update memberships set permissions_remove = array['tables.move_order'] where id = $1`, w.a.cashier)
	want(t, w.set(t, id, at, w.t1), syncapi.Rejected, "forbidden")
	w.exec(t, w.a.biz, `update memberships set permissions_remove = '{}' where id = $1`, w.a.cashier)
	want(t, w.set(t, id, at, w.t1), syncapi.Applied, "")

	// A disabled member, or one who is not staff of this outlet, is refused even with the right.
	w.exec(t, w.a.biz, `update memberships set status = 'disabled' where id = $1`, w.a.cashier)
	want(t, w.set(t, id, at, w.t1), syncapi.Rejected, "forbidden")
	w.exec(t, w.a.biz, `update memberships set status = 'active', all_outlets = false where id = $1`, w.a.cashier)
	want(t, w.set(t, id, at, w.t1), syncapi.Rejected, "forbidden")
	w.exec(t, w.a.biz, `update memberships set all_outlets = true where id = $1`, w.a.cashier)
	want(t, w.set(t, id, at, w.t1), syncapi.Applied, "")

	// With the module off the mutation is refused and the floor says so. fnb.qr_order depends on this module, so it goes first.
	if _, err := w.found.Modules.Disable(context.Background(), w.a.biz, "fnb.qr_order", platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.found.Modules.Disable(context.Background(), w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	want(t, w.set(t, id, at, w.t2), syncapi.Rejected, "module_not_active")
	if _, _, err := w.svc.Floor(context.Background(), w.a.biz, nil); err == nil {
		t.Fatal("the floor was served with the module off")
	}
	// Switching it on again brings everything back: module data is never deleted.
	if _, err := w.found.Modules.Enable(context.Background(), w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if f := w.floor(t); f[w.t1].Status != "occupied" {
		t.Fatalf("after switching on again: %+v", f)
	}
}

// Isolation as pos_app (not as the table owner): a business sees only its own areas, tables and links.
func TestTablesAreIsolatedBetweenBusinesses(t *testing.T) {
	w := newTablesWorld(t)
	at := time.Now().UTC().Add(-5 * time.Minute)
	id, _ := w.saveOpen(t, at)
	want(t, w.set(t, id, at, w.t1), syncapi.Applied, "")

	_, ts, err := w.svc.Floor(context.Background(), w.b.biz, nil)
	if err != nil || len(ts) != 1 || ts[0].ID != w.tb || len(ts[0].Bills) != 0 {
		t.Fatalf("business b sees %+v %v", ts, err)
	}
	if err := tenant.New(w.d.App).Tx(context.Background(), w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		var areas, tables, links int
		if err := tx.QueryRow(ctx, `select (select count(*) from fnb_areas where id = $1), (select count(*) from fnb_tables where id = $2),
			(select count(*) from fnb_table_bills where order_id = $3)`, w.area, w.t1, id).Scan(&areas, &tables, &links); err != nil {
			return err
		}
		if areas+tables+links != 0 {
			t.Errorf("business b reads %d areas, %d tables, %d links of business a", areas, tables, links)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Business b cannot change a table of business a by id.
	nm := "x"
	if _, err := w.svc.UpdateTable(context.Background(), w.b.biz, auth.ScopeAll(), w.t1, api.TablePatch{Name: &nm}); err == nil {
		t.Fatal("business b renamed a table of business a")
	}
}
