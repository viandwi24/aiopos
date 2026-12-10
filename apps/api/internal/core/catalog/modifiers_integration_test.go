//go:build integration

package catalog_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/platform/money"
)

func (w *world) group(name string, minSel, maxSel int, opts ...string) api.ModifierGroup {
	w.t.Helper()
	in := api.CreateModifierGroup{ID: uuid.New(), Name: name, MinSelect: minSel, MaxSelect: maxSel}
	for i, o := range opts {
		in.Options = append(in.Options, api.CreateModifierOption{ID: uuid.New(), Name: o, PriceDelta: money.IDR(1000 * i)})
	}
	g, err := w.svc.CreateModifierGroup(w.ctx, in)
	if err != nil {
		w.t.Fatalf("create group %q: %v", name, err)
	}
	return g
}

func TestModifierGroupLifecycle(t *testing.T) {
	w := newWorld(t)
	g := w.group(" Ukuran ", 1, 1, "Reguler", "Large")
	if g.Name != "Ukuran" || g.MinSelect != 1 || g.MaxSelect != 1 || len(g.Options) != 2 || g.Options[1].PriceDelta != 1000 || g.Archived {
		t.Fatalf("group: %+v", g)
	}
	if w.changes(api.EntityModifierGroup, g.ID, api.OpUpsert) != 1 {
		t.Fatal("creating a group must write one change_log entry")
	}

	// Another business sees nothing of it, and cannot add to it.
	if _, err := w.svc.GetModifierGroup(w.octx, g.ID); err == nil {
		t.Fatal("other business read the group")
	}
	if _, err := w.svc.AddModifierOption(w.octx, g.ID, api.CreateModifierOption{ID: uuid.New(), Name: "x"}); err == nil {
		t.Fatal("other business changed the group")
	}
	if gs, err := w.svc.ListModifierGroups(w.octx, true); err != nil || containsGroup(gs, g.ID) {
		t.Fatalf("other business lists the group: %v", err)
	}

	// Option changes are group changes.
	g2, err := w.svc.AddModifierOption(w.ctx, g.ID, api.CreateModifierOption{ID: uuid.New(), Name: "Jumbo", PriceDelta: 7000})
	if err != nil || len(g2.Options) != 3 || g2.Options[2].Sort != 2 || !g2.UpdatedAt.After(g.UpdatedAt) {
		t.Fatalf("add option: %+v %v", g2, err)
	}
	up, err := w.svc.UpdateModifierOption(w.ctx, g.ID, g.Options[1].ID, api.UpdateModifierOption{PriceDelta: api.Some[money.IDR](4000)})
	if err != nil || up.Options[1].PriceDelta != 4000 {
		t.Fatalf("update option: %+v %v", up, err)
	}
	if w.changes(api.EntityModifierGroup, g.ID, api.OpUpsert) != 3 {
		t.Fatal("each option change must log the group")
	}

	// Archiving options down to the minimum is fine; below it is refused.
	if _, err := w.svc.UpdateModifierOption(w.ctx, g.ID, g.Options[0].ID, api.UpdateModifierOption{Archived: api.Some(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.UpdateModifierOption(w.ctx, g.ID, g.Options[1].ID, api.UpdateModifierOption{Archived: api.Some(true)}); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.UpdateModifierOption(w.ctx, g.ID, g2.Options[2].ID, api.UpdateModifierOption{Archived: api.Some(true)})
	wantCode(t, err, "modifier_min_exceeds_options")
	_, err = w.svc.UpdateModifierGroup(w.ctx, g.ID, api.UpdateModifierGroup{MinSelect: api.Some(2), MaxSelect: api.Some(2)})
	wantCode(t, err, "modifier_min_exceeds_options")

	// Bounds.
	_, err = w.svc.UpdateModifierGroup(w.ctx, g.ID, api.UpdateModifierGroup{MaxSelect: api.Some(0)})
	wantCode(t, err, "validation_failed")
	_, err = w.svc.CreateModifierGroup(w.ctx, api.CreateModifierGroup{ID: uuid.New(), Name: "x", MinSelect: 2, MaxSelect: 1})
	wantCode(t, err, "validation_failed")
	_, err = w.svc.CreateModifierGroup(w.ctx, api.CreateModifierGroup{ID: uuid.New(), Name: "x", MinSelect: 1, MaxSelect: 1})
	wantCode(t, err, "modifier_min_exceeds_options")
	_, err = w.svc.CreateModifierGroup(w.ctx, api.CreateModifierGroup{ID: g.ID, Name: "x"})
	wantCode(t, err, "id_taken")
	_, err = w.svc.CreateModifierGroup(w.ctx, api.CreateModifierGroup{ID: uuid.New(), Name: "x", Options: []api.CreateModifierOption{{ID: uuid.New(), Name: "a", PriceDelta: -1}}})
	wantCode(t, err, "validation_failed")
}

func TestProductModifierGroups(t *testing.T) {
	w := newWorld(t)
	size := w.group("Ukuran", 1, 1, "Reguler", "Large")
	sugar := w.group("Gula", 0, 1, "Normal", "Kurang")
	p := w.product("Kopi Susu", 18000)

	before := w.changes(api.EntityProduct, p.ID, api.OpUpsert)
	got, err := w.svc.SetProductModifierGroups(w.ctx, p.ID, p.ETag(), []uuid.UUID{sugar.ID, size.ID})
	if err != nil || len(got.ModifierGroupIDs) != 2 || got.ModifierGroupIDs[0] != sugar.ID || got.ModifierGroupIDs[1] != size.ID {
		t.Fatalf("set groups: %+v %v", got.ModifierGroupIDs, err)
	}
	if w.changes(api.EntityProduct, p.ID, api.OpUpsert) != before+1 {
		t.Fatal("linking groups must log the product")
	}
	_, err = w.svc.SetProductModifierGroups(w.ctx, p.ID, p.ETag(), nil)
	wantCode(t, err, "precondition_failed")
	_, err = w.svc.SetProductModifierGroups(w.ctx, p.ID, "", []uuid.UUID{size.ID, size.ID})
	wantCode(t, err, "validation_failed")
	_, err = w.svc.SetProductModifierGroups(w.ctx, p.ID, "", []uuid.UUID{uuid.New()})
	wantCode(t, err, "validation_failed")

	// A group of another business cannot be linked.
	og, err := w.svc.CreateModifierGroup(w.octx, api.CreateModifierGroup{ID: uuid.New(), Name: "Lain"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.SetProductModifierGroups(w.ctx, p.ID, "", []uuid.UUID{og.ID})
	wantCode(t, err, "validation_failed")

	// Archiving a group hides it from the product and tells the devices the product changed.
	before = w.changes(api.EntityProduct, p.ID, api.OpUpsert)
	if _, err := w.svc.UpdateModifierGroup(w.ctx, sugar.ID, api.UpdateModifierGroup{Archived: api.Some(true)}); err != nil {
		t.Fatal(err)
	}
	if w.changes(api.EntityModifierGroup, sugar.ID, api.OpArchive) != 1 || w.changes(api.EntityProduct, p.ID, api.OpUpsert) != before+1 {
		t.Fatal("archiving a group must log the group (archive) and its products")
	}
	pp, err := w.svc.GetProduct(w.ctx, p.ID)
	if err != nil || len(pp.ModifierGroupIDs) != 1 || pp.ModifierGroupIDs[0] != size.ID {
		t.Fatalf("archived group still on the product: %+v %v", pp.ModifierGroupIDs, err)
	}
	_, err = w.svc.SetProductModifierGroups(w.ctx, p.ID, "", []uuid.UUID{sugar.ID})
	wantCode(t, err, "validation_failed")
	if _, err := w.svc.UpdateModifierGroup(w.ctx, sugar.ID, api.UpdateModifierGroup{Archived: api.Some(false)}); err != nil {
		t.Fatal(err)
	}
	pp, _ = w.svc.GetProduct(w.ctx, p.ID)
	if len(pp.ModifierGroupIDs) != 2 {
		t.Fatalf("restored group is back on the product: %+v", pp.ModifierGroupIDs)
	}

	// One group serves many products (CORE-09 rule 3); [] removes them all.
	q := w.product("Teh", 8000)
	if _, err := w.svc.SetProductModifierGroups(w.ctx, q.ID, "", []uuid.UUID{sugar.ID}); err != nil {
		t.Fatal(err)
	}
	if got, err := w.svc.SetProductModifierGroups(w.ctx, p.ID, "", []uuid.UUID{}); err != nil || len(got.ModifierGroupIDs) != 0 {
		t.Fatalf("clear: %+v %v", got.ModifierGroupIDs, err)
	}
	if qq, _ := w.svc.GetProduct(w.ctx, q.ID); len(qq.ModifierGroupIDs) != 1 {
		t.Fatal("clearing one product touched another")
	}
}

func TestModifierTablesIsolation(t *testing.T) {
	w := newWorld(t)
	g := w.group("Ukuran", 0, 1, "Reguler")
	// Seen from the other business through the database role the API uses: nothing.
	var n int
	tx, err := w.d.App.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(context.Background(), `select set_config('app.business_id', $1, true)`, w.other.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(context.Background(), `select count(*) from modifiers where group_id = $1`, g.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("other business sees %d options (%v)", n, err)
	}
	if _, err := tx.Exec(context.Background(), `insert into modifiers (id, business_id, group_id, name) values ($1, $2, $3, 'x')`, uuid.New(), w.biz, g.ID); err == nil {
		t.Fatal("other business inserted an option into our group")
	}
}

func containsGroup(gs []api.ModifierGroup, id uuid.UUID) bool {
	for _, g := range gs {
		if g.ID == id {
			return true
		}
	}
	return false
}
