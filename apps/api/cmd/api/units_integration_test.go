//go:build integration

package main

// PAR-06 retail.units end to end over real Postgres: the admin setup of a variant, the unit of a sold line pushed
// right after order.complete, the stock the conversion takes (and gives back on a refund), the price check, the
// module switch, the sync entity and row level security as pos_app. It lives in cmd/api because only the composition
// root joins core, the registry, the dispatcher and sync.

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/units"
	"pos/api/internal/modules/units/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

type unitsRig struct {
	*cashWorld
	found *foundation
	usvc  *units.Service
	stk   *stock.Service
}

// newUnitsRig is the cash world (every module on for both shops) with the units mutation registered.
func newUnitsRig(t *testing.T) *unitsRig {
	t.Helper()
	c := newCashWorld(t)
	found, err := newFoundation(tenant.New(c.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	registerUnitsSync(c.salesWorld.svc, found.Modules)
	return &unitsRig{cashWorld: c, found: found, usvc: units.NewService(tenant.New(c.d.App), found.Modules), stk: stock.New(tenant.New(c.d.App))}
}

func (r *unitsRig) settle(t *testing.T) {
	t.Helper()
	settle(t, r.found, r.d.Owner, r.a.biz, r.b.biz)
	r.deliveryErrors(t)
}

func (r *unitsRig) deliveryErrors(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	tx, _ := r.d.Owner.Begin(ctx)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, _ = tx.Exec(ctx, "select set_config('app.business_id', $1, true)", r.a.biz.String())
	rows, _ := tx.Query(ctx, `select subscriber, last_error from event_deliveries where status <> 'done'`)
	defer rows.Close()
	for rows.Next() {
		var sub string
		var msg *string
		_ = rows.Scan(&sub, &msg)
		if msg != nil {
			t.Logf("failed delivery %s: %s", sub, *msg)
		}
	}
}

func (r *unitsRig) onHand(t *testing.T, variant uuid.UUID) string {
	t.Helper()
	lv, _, err := r.stk.Levels(context.Background(), r.a.biz, stockapi.LevelQuery{Outlets: []uuid.UUID{r.a.outlet}, VariantID: &variant})
	if err != nil || len(lv) != 1 {
		t.Fatalf("level of %s: %v %v", variant, lv, err)
	}
	return lv[0].OnHand
}

func (r *unitsRig) movements(t *testing.T, reason string) int {
	t.Helper()
	return r.count(t, r.a.biz, `select count(*) from stock_movements where business_id = $1 and reason = $2`, r.a.biz, reason)
}

func (r *unitsRig) lines(t *testing.T, order uuid.UUID, lines ...map[string]any) syncapi.Result {
	t.Helper()
	return r.send(t, api.MutationLines, r.cashier, uuid.Nil, map[string]any{"order_id": order, "lines": lines})
}

func unitLine(line uuid.UUID, unit *uuid.UUID, name string, factor int64) map[string]any {
	return map[string]any{"line_id": line, "unit_id": unit, "unit_name": name, "unit_factor_milli": factor}
}

func unitsCode(err error, code string) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code() == code
}

// dusSetup: coffee comes in a dus of 12 at Rp15.000 (the price the test sale carries), with a tier from 3 dus.
func dusSetup(dus uuid.UUID) api.Input {
	code := "8991234"
	return api.Input{
		BaseUnit:  "pcs",
		BaseTiers: []api.Tier{{MinQtyMilli: 12000, Price: 13000}},
		Units: []api.Unit{{ID: dus, Name: "Dus", FactorMilli: 12000, Price: 15000, Barcode: &code,
			Tiers: []api.Tier{{MinQtyMilli: 3000, Price: 14000}}}},
	}
}

func TestUnitsSaleTakesTheBaseUnitStockAndARefundGivesItBack(t *testing.T) {
	r := newUnitsRig(t)
	ctx := context.Background()
	dus := uuid.New()
	if _, err := r.usvc.Put(ctx, r.a.biz, r.a.coffee, dusSetup(dus), api.Actor{}); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)
	s := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	coffeeLine, teaLine := s.lines[0]["id"].(uuid.UUID), s.lines[1]["id"].(uuid.UUID)

	// The units reach the server just after the sale, here before the outbox dispatcher has run: 2 dus = 24 pcs.
	want(t, r.lines(t, s.id(), unitLine(coffeeLine, &dus, "Dus", 12000)), syncapi.Applied, "")
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-24" {
		t.Fatalf("coffee on hand %s, want -24 (2 dus of 12)", got)
	}
	if got := r.onHand(t, r.a.tea); got != "-1" {
		t.Fatalf("tea on hand %s, want -1 (no unit, the core's movement alone)", got)
	}
	if n := r.movements(t, "unit_sale"); n != 1 {
		t.Fatalf("%d unit_sale movements, want 1", n)
	}

	// Sent again (a retry) and the order.paid delivered again: nothing more is taken.
	want(t, r.lines(t, s.id(), unitLine(coffeeLine, &dus, "Dus", 12000)), syncapi.Applied, "")
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-24" || r.movements(t, "unit_sale") != 1 {
		t.Fatalf("a retry moved stock: coffee %s", got)
	}

	// A refund of one dus with "kembalikan ke stok" on gives back 1 (core) + 11 (conversion); one without restock
	// gives nothing back, from either.
	want(t, r.closeShift(t, r.owner, shift, 120000, ""), syncapi.Applied, "")
	today := r.open(t, r.cashier, 50000)
	want(t, r.send(t, "refund.create", r.cashier, r.supervisor, refundBody(s.id(), today, "returned", 16650,
		[]map[string]any{rline(coffeeLine, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	damaged := refundBody(s.id(), today, "returned", 16650, []map[string]any{rline(coffeeLine, "1")}, rpay("cash", 16650))
	damaged["refund"].(map[string]any)["restock"] = false
	want(t, r.send(t, "refund.create", r.cashier, r.supervisor, damaged), syncapi.Applied, "")
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-12" {
		t.Fatalf("coffee after refunds %s, want -12 (-24 + 1 + 11)", got)
	}
	if n := r.movements(t, "unit_return"); n != 1 {
		t.Fatalf("%d unit_return movements, want 1", n)
	}
	_ = teaLine

	// The stock ledger stays append-only and its balance equals its sum (ADR-0008).
	if n := r.count(t, r.a.biz, `select count(*) from stock_balances b where on_hand <>
		(select coalesce(sum(qty_delta), 0) from stock_movements m where m.business_id = b.business_id and m.outlet_id = b.outlet_id and m.variant_id = b.variant_id)`); n != 0 {
		t.Fatalf("%d balances differ from their movements", n)
	}
}

func TestUnitsArriveAfterTheOrderPaidEventWasDelivered(t *testing.T) {
	r := newUnitsRig(t)
	ctx := context.Background()
	dus := uuid.New()
	if _, err := r.usvc.Put(ctx, r.a.biz, r.a.coffee, dusSetup(dus), api.Actor{}); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)
	s := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	r.settle(t) // order.paid is delivered before the units are known: the core takes 2, the module nothing yet
	if got := r.onHand(t, r.a.coffee); got != "-2" {
		t.Fatalf("coffee on hand %s, want -2", got)
	}
	want(t, r.lines(t, s.id(), unitLine(s.lines[0]["id"].(uuid.UUID), &dus, "Dus", 12000)), syncapi.Applied, "")
	if got := r.onHand(t, r.a.coffee); got != "-24" {
		t.Fatalf("coffee on hand %s after the units arrived, want -24", got)
	}
}

func TestUnitsBelowOneBaseUnitTakeLess(t *testing.T) {
	r := newUnitsRig(t)
	ctx := context.Background()
	// Base kg; a gram is 0,001 kg. The core takes the quantity as sold (2 for "2 gram"); the module gives back the rest.
	gram := uuid.New()
	if _, err := r.usvc.Put(ctx, r.a.biz, r.a.coffee, api.Input{BaseUnit: "kg", Units: []api.Unit{{ID: gram, Name: "gram", FactorMilli: 1, Price: 15000}}}, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)
	s := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	want(t, r.lines(t, s.id(), unitLine(s.lines[0]["id"].(uuid.UUID), &gram, "gram", 1)), syncapi.Applied, "")
	r.settle(t)
	// 2 gram = 0,002 kg: the core took 2, the conversion returns 1,998.
	if got := r.onHand(t, r.a.coffee); got != "-0.002" {
		t.Fatalf("coffee on hand %s, want -0.002", got)
	}
}

func TestUnitsPriceThatTheUnitDoesNotAllowIsFlagged(t *testing.T) {
	r := newUnitsRig(t)
	ctx := context.Background()
	dus := uuid.New()
	in := dusSetup(dus)
	in.Units[0].Price = 20000 // the server's dus costs more than the Rp15.000 the line carries
	if _, err := r.usvc.Put(ctx, r.a.biz, r.a.coffee, in, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)
	s := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	line := s.lines[0]["id"].(uuid.UUID)
	res := r.lines(t, s.id(), unitLine(line, &dus, "Dus", 12000))
	want(t, res, syncapi.NeedsReview, api.ReviewPriceUnverified)
	if n := r.count(t, r.a.biz, `select count(*) from units_order_lines where price_matches = false and expected_price = 20000`); n != 1 {
		t.Fatalf("%d flagged unit lines, want 1", n)
	}
	// The sale itself stands and stock still follows the unit.
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-24" {
		t.Fatalf("coffee on hand %s, want -24", got)
	}
}

func TestUnitsMutationIsRefusedWhenItDoesNotFit(t *testing.T) {
	r := newUnitsRig(t)
	shift := r.open(t, r.cashier, 100000)
	s := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	line := s.lines[0]["id"].(uuid.UUID)
	want(t, r.lines(t, uuid.New(), unitLine(line, nil, "pcs", 1000)), syncapi.Rejected, api.RejectUnknownOrder)
	want(t, r.lines(t, s.id(), unitLine(uuid.New(), nil, "pcs", 1000)), syncapi.Rejected, api.RejectUnknownLine)
	want(t, r.lines(t, s.id(), unitLine(line, nil, "pcs", 0)), syncapi.Rejected, api.RejectInvalidPayload)
	want(t, r.lines(t, s.id()), syncapi.Rejected, api.RejectInvalidPayload)
	if n := r.count(t, r.a.biz, `select count(*) from units_order_lines`); n != 0 {
		t.Fatalf("%d unit lines written by refused mutations", n)
	}
	// A unit line is a fact: it cannot be changed or deleted (ADR-0007).
	want(t, r.lines(t, s.id(), unitLine(line, nil, "pcs", 1000)), syncapi.Applied, "")
	err := tenant.New(r.d.App).Tx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update units_order_lines set unit_name = 'x'`)
		return err
	})
	if err == nil {
		t.Fatal("a unit line was updated")
	}
}

func TestUnitsAdminRulesAndSyncEntity(t *testing.T) {
	r := newUnitsRig(t)
	ctx := context.Background()
	by := api.Actor{}
	dus := uuid.New()

	// A plain variant reads as not configured.
	v, err := r.usvc.Get(ctx, r.a.biz, r.a.coffee)
	if err != nil || v.Configured || v.BasePrice != 15000 {
		t.Fatalf("plain variant: %+v, %v", v, err)
	}
	v, err = r.usvc.Put(ctx, r.a.biz, r.a.coffee, dusSetup(dus), by)
	if err != nil || !v.Configured || len(v.Units) != 1 || len(v.Units[0].Tiers) != 1 || len(v.BaseTiers) != 1 {
		t.Fatalf("saved: %+v, %v", v, err)
	}
	bad := func(name string, mutate func(*api.Input), code string) {
		t.Helper()
		in := dusSetup(uuid.New())
		in.Units[0].Barcode = nil
		mutate(&in)
		if _, err := r.usvc.Put(ctx, r.a.biz, r.a.tea, in, by); !unitsCode(err, code) {
			t.Errorf("%s: %v, want %s", name, err, code)
		}
	}
	bad("empty base unit", func(in *api.Input) { in.BaseUnit = " " }, "units_invalid")
	bad("factor zero", func(in *api.Input) { in.Units[0].FactorMilli = 0 }, "units_invalid")
	bad("factor too large", func(in *api.Input) { in.Units[0].FactorMilli = units.MaxFactorMilli + 1 }, "units_invalid")
	bad("same name as the base unit", func(in *api.Input) { in.Units[0].Name = "PCS" }, "units_invalid")
	bad("negative price", func(in *api.Input) { in.Units[0].Price = -1 }, "units_invalid")
	bad("duplicate tier", func(in *api.Input) {
		in.BaseTiers = []api.Tier{{MinQtyMilli: 5000, Price: 1}, {MinQtyMilli: 5000, Price: 2}}
	}, "units_invalid")
	bad("tier at zero", func(in *api.Input) { in.BaseTiers = []api.Tier{{MinQtyMilli: 0, Price: 1}} }, "units_invalid")
	if _, err := r.usvc.Put(ctx, r.a.biz, uuid.New(), dusSetup(uuid.New()), by); !unitsCode(err, "units_not_found") {
		t.Errorf("unknown variant: %v", err)
	}
	// Another variant may not take a barcode a unit already carries; the unit id of shop a is not shop b's to reuse.
	taken := dusSetup(uuid.New())
	if _, err := r.usvc.Put(ctx, r.a.biz, r.a.tea, taken, by); !unitsCode(err, "units_barcode_taken") {
		t.Errorf("barcode of another variant: %v", err)
	}
	if _, err := r.usvc.Put(ctx, r.b.biz, r.b.coffee, dusSetup(dus), by); !unitsCode(err, "units_invalid") {
		t.Errorf("unit id of another business: %v", err)
	}

	// The device sees the setup (entity variant_units, id = variant) with the tiers; replacing the units archives the old.
	devSee := func() []syncapi.Item {
		var items []syncapi.Item
		err := tenant.New(r.d.App).Tx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			items, err = units.VariantReader().Snapshot(ctx, tx, r.a.dev(), uuid.Nil, 50)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	items := devSee()
	if len(items) != 1 || items[0].ID != r.a.coffee || !strings.Contains(string(items[0].Data), `"factor_milli":12000`) ||
		!strings.Contains(string(items[0].Data), `"min_qty_milli":3000`) {
		t.Fatalf("device snapshot: %+v", items)
	}
	pack := uuid.New()
	v, err = r.usvc.Put(ctx, r.a.biz, r.a.coffee, api.Input{BaseUnit: "pcs", Units: []api.Unit{{ID: pack, Name: "Pak", FactorMilli: 6000, Price: 8000}}}, by)
	if err != nil || len(v.Units) != 1 || v.Units[0].Name != "Pak" || len(v.BaseTiers) != 0 {
		t.Fatalf("replaced: %+v, %v", v, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from units_variant_units where archived_at is not null`); n != 1 {
		t.Fatalf("%d archived units, want the old dus kept", n)
	}
	list, err := r.usvc.List(ctx, r.a.biz)
	if err != nil || len(list) != 1 || list[0].UnitsCount != 1 || list[0].BaseUnit != "pcs" {
		t.Fatalf("list: %+v, %v", list, err)
	}

	// Removing the setup sends an archive to devices and the variant is plain again.
	if err := r.usvc.Remove(ctx, r.a.biz, r.a.coffee, by); err != nil {
		t.Fatal(err)
	}
	if got := devSee(); len(got) != 0 {
		t.Fatalf("snapshot after removal: %+v", got)
	}
	if n := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'variant_units' and op = 'archive'`); n != 1 {
		t.Fatalf("%d archive changes, want 1", n)
	}
	if err := r.usvc.Remove(ctx, r.a.biz, r.a.coffee, by); !unitsCode(err, "units_not_found") {
		t.Fatalf("removing twice: %v", err)
	}
}

func TestUnitsRowsAreIsolatedByBusinessAndOffByDefault(t *testing.T) {
	r := newUnitsRig(t)
	ctx := context.Background()
	if _, err := r.usvc.Put(ctx, r.a.biz, r.a.coffee, dusSetup(uuid.New()), api.Actor{}); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)
	s := r.mixedSale(t, shift, time.Now().Add(-time.Hour))
	want(t, r.lines(t, s.id(), unitLine(s.lines[0]["id"].(uuid.UUID), nil, "pcs", 1000)), syncapi.Applied, "")

	// Shop b's transaction as pos_app sees none of shop a's rows, and cannot write one for shop a.
	err := tenant.New(r.d.App).Tx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"units_variants", "units_variant_units", "units_price_tiers", "units_order_lines"} {
			var n int
			if err := tx.QueryRow(ctx, `select count(*) from `+table).Scan(&n); err != nil || n != 0 {
				t.Errorf("shop b sees %d rows of %s (%v)", n, table, err)
			}
		}
		if _, err := tx.Exec(ctx, `insert into units_variants (business_id, variant_id, base_unit) values ($1, $2, 'pcs')`, r.a.biz, r.a.tea); err == nil {
			t.Error("shop b wrote a unit setup for shop a")
		}
		return errors.New("rollback")
	})
	if err == nil || err.Error() != "rollback" {
		t.Fatalf("unexpected: %v", err)
	}

	// With the module off the admin and the mutation refuse; nothing is deleted (data stays for a later switch-on).
	if _, err := r.found.Modules.Disable(ctx, r.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.usvc.Get(ctx, r.a.biz, r.a.coffee); !unitsCode(err, "module_not_active") {
		t.Fatalf("admin with the module off: %v", err)
	}
	want(t, r.lines(t, s.id(), unitLine(s.lines[1]["id"].(uuid.UUID), nil, "pcs", 1000)), syncapi.Rejected, api.RejectModuleInactive)
}
