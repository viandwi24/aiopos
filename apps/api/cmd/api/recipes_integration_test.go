//go:build integration

package main

// MOD-03 (docs/specs/modules/fnb-recipes.md): ingredients follow sales, voids and refunds through
// the outbox subscription main.go wires, exactly once per source line; manual movements and counts;
// HPP in whole rupiah; isolation between businesses as pos_app. Real Postgres.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/recipes"
	"pos/api/internal/modules/recipes/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

type recipesWorld struct {
	*cashWorld
	found *foundation
	svc   *recipes.Service
	// ingredients of business a
	beans, milk, tea uuid.UUID
}

func newRecipesWorld(t *testing.T) *recipesWorld {
	t.Helper()
	c := newCashWorld(t)
	found, err := newFoundation(tenant.New(c.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	w := &recipesWorld{cashWorld: c, found: found, svc: recipes.NewService(tenant.New(c.d.App), found.Modules, nil)}
	w.beans, w.milk, w.tea = uuid.New(), uuid.New(), uuid.New()
	ctx := context.Background()
	for _, in := range []api.NewIngredient{
		{ID: w.beans, Name: "Biji kopi", Unit: "g", CostPerK: 120000, MinQty: 200, InitialQty: 1000},
		{ID: w.milk, Name: "Susu", Unit: "ml", CostPerK: 20000, InitialQty: 500},
		{ID: w.tea, Name: "Teh", Unit: "g", CostPerK: 80000},
	} {
		if _, err := w.svc.CreateIngredient(ctx, w.a.biz, api.Actor{}, in); err != nil {
			t.Fatal(err)
		}
	}
	setRecipe(t, w, w.a.coffee, []api.RecipeLine{{IngredientID: w.beans, Qty: 18}, {IngredientID: w.milk, Qty: 100}})
	setRecipe(t, w, w.a.tea, []api.RecipeLine{{IngredientID: w.tea, Qty: 3}})
	return w
}

func setRecipe(t *testing.T, w *recipesWorld, variant uuid.UUID, lines []api.RecipeLine) {
	t.Helper()
	if _, err := w.svc.SetRecipe(context.Background(), w.a.biz, variant, lines); err != nil {
		t.Fatal(err)
	}
}

func (w *recipesWorld) settle(t *testing.T) {
	t.Helper()
	settle(t, w.found, w.d.Owner, w.a.biz, w.b.biz)
}

func (w *recipesWorld) onHand(t *testing.T, ing uuid.UUID) int {
	t.Helper()
	return w.count(t, w.a.biz, `select on_hand from fnb_ingredients where business_id = $1 and id = $2`, w.a.biz, ing)
}

func (w *recipesWorld) moves(t *testing.T, reason string) int {
	t.Helper()
	return w.count(t, w.a.biz, `select count(*) from fnb_ingredient_movements where business_id = $1 and reason = $2`, w.a.biz, reason)
}

// ledgerMatches checks the cached balance against the sum of the ledger for every ingredient.
func (w *recipesWorld) ledgerMatches(t *testing.T) {
	t.Helper()
	if n := w.count(t, w.a.biz, `select count(*) from fnb_ingredients i where i.business_id = $1 and i.on_hand <>
		coalesce((select sum(qty_delta) from fnb_ingredient_movements m where m.business_id = i.business_id and m.ingredient_id = i.id), 0)`, w.a.biz); n != 0 {
		t.Fatalf("%d ingredients whose balance is not the sum of their movements", n)
	}
}

// redeliver runs the subscription again with an event, as the dispatcher would after a crash.
func (w *recipesWorld) redeliver(t *testing.T, typ string, payload map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(payload)
	ev := events.Event{ID: uuid.New(), Type: typ, BusinessID: w.a.biz, OccurredAt: time.Now(), Payload: raw}
	mod := recipes.Module()
	if err := tenant.New(w.d.App).Tx(context.Background(), w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return mod.Subscriptions[0].Handle(ctx, tx, ev)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRecipesFollowSalesRefundsAndVoidsExactlyOnce(t *testing.T) {
	w := newRecipesWorld(t)
	shift := w.open(t, w.cashier, 100000)
	s := w.mixedSale(t, shift, time.Now().Add(-time.Hour)) // 2 coffee, 1 tea
	coffeeLine, teaLine := s.lines[0]["id"].(uuid.UUID), s.lines[1]["id"].(uuid.UUID)
	w.settle(t)

	// 2 x (18 g beans, 100 ml milk) and 1 x 3 g tea.
	if got := w.onHand(t, w.beans); got != 1000-36 {
		t.Fatalf("beans %d, want 964", got)
	}
	if got := w.onHand(t, w.milk); got != 300 {
		t.Fatalf("milk %d, want 300", got)
	}
	if got := w.onHand(t, w.tea); got != -3 {
		t.Fatalf("tea %d, want -3 (a sale is never blocked)", got)
	}
	if n := w.moves(t, "consume"); n != 3 {
		t.Fatalf("%d consume movements, want 3", n)
	}

	// The same order.paid delivered again moves nothing.
	w.redeliver(t, "order.paid", map[string]any{"order_id": s.id()})
	if got := w.onHand(t, w.beans); got != 964 || w.moves(t, "consume") != 3 {
		t.Fatalf("redelivery moved ingredients: beans %d", got)
	}

	// Low warning: tea is below zero, beans (964) are above their minimum of 200.
	low, err := w.svc.Ingredients(context.Background(), w.a.biz, api.IngredientFilter{LowOnly: true})
	if err != nil || len(low) != 1 || low[0].ID != w.tea || !low[0].Negative || low[0].HasCost {
		t.Fatalf("low %+v %v", low, err)
	}

	// One of the two coffees is refunded and goes back to the shelf; the tea is refunded as damaged.
	want(t, w.closeShift(t, w.owner, shift, 120000, ""), syncapi.Applied, "")
	today := w.open(t, w.cashier, 50000)
	want(t, w.send(t, "refund.create", w.cashier, w.supervisor, refundBody(s.id(), today, "returned", 16650,
		[]map[string]any{rline(coffeeLine, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	damaged := refundBody(s.id(), today, "returned", 22200, []map[string]any{rline(teaLine, "1")}, rpay("card", 22200))
	damaged["refund"].(map[string]any)["restock"] = false
	want(t, w.send(t, "refund.create", w.cashier, w.supervisor, damaged), syncapi.Applied, "")
	w.settle(t)
	if got := w.onHand(t, w.beans); got != 964+18 {
		t.Fatalf("beans after refund %d, want 982", got)
	}
	if got := w.onHand(t, w.milk); got != 400 {
		t.Fatalf("milk after refund %d, want 400", got)
	}
	if got := w.onHand(t, w.tea); got != -3 {
		t.Fatalf("tea after a refund without restock %d, want -3", got)
	}
	if n := w.moves(t, "refund_return"); n != 2 {
		t.Fatalf("%d refund_return movements, want 2", n)
	}

	// A line voided after it consumed gives its consumption back once, however often the event comes.
	w.exec(t, w.a.biz, `update order_lines set status = 'voided', void_reason = 'test', voided_by = created_by where business_id = $1 and id = $2`, w.a.biz, teaLine)
	for i := 0; i < 2; i++ {
		w.redeliver(t, "order.line_voided", map[string]any{"order_id": s.id()})
	}
	if got := w.onHand(t, w.tea); got != 0 {
		t.Fatalf("tea after the void %d, want 0", got)
	}
	if n := w.moves(t, "void_return"); n != 1 {
		t.Fatalf("%d void_return movements, want 1", n)
	}
	w.ledgerMatches(t)

	// The ledger cannot be rewritten (ADR-0008).
	err = tenant.New(w.d.App).Tx(context.Background(), w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update fnb_ingredient_movements set qty_delta = 5 where business_id = $1`, w.a.biz)
		return err
	})
	if err == nil {
		t.Fatal("an ingredient movement was updated")
	}
}

func TestRecipesManualMovementsCountAndHpp(t *testing.T) {
	w := newRecipesWorld(t)
	ctx := context.Background()
	actor := api.Actor{}

	id := uuid.New()
	in := api.MovementInput{ID: id, IngredientID: w.beans, Kind: api.KindReceive, Qty: 500, Note: "Beli 500 g"}
	for i := 0; i < 2; i++ { // the same id twice writes one movement
		if _, err := w.svc.Record(ctx, w.a.biz, actor, in); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.onHand(t, w.beans); got != 1500 {
		t.Fatalf("beans %d, want 1500", got)
	}
	if _, err := w.svc.Record(ctx, w.a.biz, actor, api.MovementInput{ID: id, IngredientID: w.milk, Kind: api.KindReceive, Qty: 5}); !isCode(err, "movement_id_taken") {
		t.Fatalf("id of another ingredient: %v", err)
	}

	// A count writes the difference with the shelf; the same count again, with a new id, matches and writes nothing.
	count := api.MovementInput{ID: uuid.New(), IngredientID: w.beans, Kind: api.KindCount, Qty: 1450}
	m, err := w.svc.Record(ctx, w.a.biz, actor, count)
	if err != nil || m.QtyDelta != -50 || m.Reason != "opname" {
		t.Fatalf("count %+v %v", m, err)
	}
	count.ID = uuid.New()
	if m, err = w.svc.Record(ctx, w.a.biz, actor, count); err != nil || m.QtyDelta != 0 {
		t.Fatalf("matching count %+v %v", m, err)
	}
	if got := w.moves(t, "opname"); got != 1 {
		t.Fatalf("%d opname movements, want 1", got)
	}
	for _, bad := range []api.MovementInput{
		{ID: uuid.New(), IngredientID: w.beans, Kind: api.KindReceive, Qty: 0},
		{ID: uuid.New(), IngredientID: w.beans, Kind: api.KindAdjustment, Qty: 0},
		{ID: uuid.New(), IngredientID: w.beans, Kind: api.KindCount, Qty: -1},
		{ID: uuid.New(), IngredientID: w.beans, Kind: "nope", Qty: 1},
	} {
		if _, err := w.svc.Record(ctx, w.a.biz, actor, bad); !isCode(err, "invalid_movement") {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	w.ledgerMatches(t)

	// A second ingredient with the same name (any case) is refused.
	_, err = w.svc.CreateIngredient(ctx, w.a.biz, actor, api.NewIngredient{ID: uuid.New(), Name: "SUSU", Unit: "ml"})
	if !isCode(err, "ingredient_name_taken") {
		t.Fatalf("duplicate name: %v", err)
	}
	// Quantities and prices stay inside the bounds that keep every sum (HPP, consumption) below the bigint limit.
	for name, in := range map[string]api.NewIngredient{
		"price": {ID: uuid.New(), Name: "Mahal", Unit: "g", CostPerK: api.MaxCostPerK + 1},
		"qty":   {ID: uuid.New(), Name: "Banyak", Unit: "g", InitialQty: api.MaxQty + 1},
	} {
		if _, err := w.svc.CreateIngredient(ctx, w.a.biz, actor, in); !isCode(err, "invalid_ingredient") {
			t.Fatalf("%s over the bound: %v", name, err)
		}
	}
	if _, err := w.svc.SetRecipe(ctx, w.a.biz, w.a.coffee, []api.RecipeLine{{IngredientID: w.beans, Qty: api.MaxQty + 1}}); !isCode(err, "invalid_recipe") {
		t.Fatalf("recipe quantity over the bound: %v", err)
	}
	// Recipe rules.
	if _, err := w.svc.SetRecipe(ctx, w.a.biz, w.a.coffee, []api.RecipeLine{{IngredientID: w.beans, Qty: 1}, {IngredientID: w.beans, Qty: 2}}); !isCode(err, "invalid_recipe") {
		t.Fatalf("duplicate ingredient: %v", err)
	}
	if _, err := w.svc.SetRecipe(ctx, w.a.biz, uuid.New(), nil); !isCode(err, "unknown_variant") {
		t.Fatalf("unknown variant: %v", err)
	}

	// HPP: (18 x 120000 + 100 x 20000) / 1000 = 4160 rupiah for a Rp15.000 coffee; margin in basis points rounds down.
	rows, err := w.svc.Hpp(ctx, w.a.biz)
	if err != nil {
		t.Fatal(err)
	}
	var coffee *api.HppRow
	for i := range rows {
		if rows[i].VariantID == w.a.coffee {
			coffee = &rows[i]
		}
	}
	if coffee == nil || !coffee.HasRecipe || coffee.Hpp != 4160 || coffee.Margin != 10840 || coffee.MarginBP == nil || *coffee.MarginBP != 7226 {
		t.Fatalf("coffee hpp %+v", coffee)
	}
}

func TestRecipesAreIsolatedAndSwitchedByTheModule(t *testing.T) {
	w := newRecipesWorld(t)
	ctx := context.Background()

	// Business b has the module on and nothing of a's.
	if items, err := w.svc.Ingredients(ctx, w.b.biz, api.IngredientFilter{IncludeArchived: true}); err != nil || len(items) != 0 {
		t.Fatalf("b sees %v %v", items, err)
	}
	if _, err := w.svc.Record(ctx, w.b.biz, api.Actor{}, api.MovementInput{ID: uuid.New(), IngredientID: w.beans, Kind: api.KindReceive, Qty: 1}); !isCode(err, "not_found") {
		t.Fatalf("b writes to a's ingredient: %v", err)
	}
	if _, err := w.svc.SetRecipe(ctx, w.b.biz, w.a.coffee, nil); !isCode(err, "unknown_variant") {
		t.Fatalf("b changes a's recipe: %v", err)
	}
	// As pos_app with b's context, the tables of a are empty to a raw query.
	for _, table := range []string{"fnb_ingredients", "fnb_recipes", "fnb_ingredient_movements"} {
		var n int
		err := tenant.New(w.d.App).ReadTx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from `+table).Scan(&n)
		})
		if err != nil || n != 0 {
			t.Fatalf("%s as b: %d rows, %v", table, n, err)
		}
	}
	// Writing a row for a from b's context is refused by the policy.
	err := tenant.New(w.d.App).Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into fnb_ingredients (id, business_id, name, unit) values ($1, $2, 'X', 'g')`, uuid.New(), w.a.biz)
		return err
	})
	if err == nil {
		t.Fatal("b inserted an ingredient for a")
	}

	// Module off: every call answers 409 module_not_active and nothing is lost.
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Ingredients(ctx, w.a.biz, api.IngredientFilter{}); !isCode(err, "module_not_active") {
		t.Fatalf("module off: %v", err)
	}
	if _, err := w.svc.Hpp(ctx, w.a.biz); !isCode(err, "module_not_active") {
		t.Fatalf("hpp with the module off: %v", err)
	}
	if _, err := w.found.Modules.Enable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if items, err := w.svc.Ingredients(ctx, w.a.biz, api.IngredientFilter{}); err != nil || len(items) != 3 {
		t.Fatalf("after switching on again: %v %v", items, err)
	}
}

func isCode(err error, code string) bool {
	var e *apperr.Error
	return errors.As(err, &e) && e.Code() == code
}
