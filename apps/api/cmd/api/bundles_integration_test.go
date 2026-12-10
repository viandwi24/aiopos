//go:build integration

package main

// PAR-17 retail.bundles end to end over real Postgres: the admin setup of a bundle, the components a paid bundle
// line takes from stock (and gives back, in proportion, on a refund), the copy a sale keeps when the bundle is edited
// later, the sync entity, the module switch and row level security as pos_app. It lives in cmd/api because only the
// composition root joins core, the registry, the dispatcher and sync.

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pos/api/internal/core/catalog"
	catalogapi "pos/api/internal/core/catalog/api"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/bundles"
	"pos/api/internal/modules/bundles/api"
	"pos/api/internal/platform/tenant"
)

type bundlesRig struct {
	*cashWorld
	found   *foundation
	svc     *bundles.Service
	stk     *stock.Service
	product uuid.UUID // the bundle product of shop a: untracked, one variant at Rp15.000
	variant uuid.UUID
}

func newBundlesRig(t *testing.T) *bundlesRig {
	t.Helper()
	c := newCashWorld(t)
	found, err := newFoundation(tenant.New(c.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	registerBundlesSync(c.salesWorld.svc)
	r := &bundlesRig{cashWorld: c, found: found, svc: bundles.NewService(tenant.New(c.d.App), found.Modules),
		stk: stock.New(tenant.New(c.d.App)), product: uuid.New(), variant: uuid.New()}
	c.exec(t, c.a.biz, `insert into products (id, business_id, name, track_stock) values ($1, $2, 'Paket Hemat', false)`, r.product, c.a.biz)
	c.exec(t, c.a.biz, `insert into product_variants (id, business_id, product_id, is_default, sku, price)
		values ($1, $2, $3, true, $4, 15000)`, r.variant, c.a.biz, r.product, "S"+r.variant.String())
	return r
}

// hemat: 2 coffee and 1 tea per bundle.
func (r *bundlesRig) hemat() []api.ComponentInput {
	return []api.ComponentInput{{VariantID: r.a.coffee, Qty: 2}, {VariantID: r.a.tea, Qty: 1}}
}

func (r *bundlesRig) settle(t *testing.T) {
	t.Helper()
	settle(t, r.found, r.d.Owner, r.a.biz, r.b.biz)
}

func (r *bundlesRig) onHand(t *testing.T, variant uuid.UUID) string {
	t.Helper()
	lv, _, err := r.stk.Levels(context.Background(), r.a.biz, stockapi.LevelQuery{Outlets: []uuid.UUID{r.a.outlet}, VariantID: &variant})
	if err != nil || len(lv) != 1 {
		t.Fatalf("level of %s: %v %v", variant, lv, err)
	}
	return lv[0].OnHand
}

func (r *bundlesRig) onHandAt(t *testing.T, outlet, variant uuid.UUID) string {
	t.Helper()
	lv, _, err := r.stk.Levels(context.Background(), r.a.biz, stockapi.LevelQuery{Outlets: []uuid.UUID{outlet}, VariantID: &variant})
	if err != nil || len(lv) != 1 {
		t.Fatalf("level of %s: %v %v", variant, lv, err)
	}
	return lv[0].OnHand
}

// sellBundles pays a sale of 2 bundles (Rp15.000 each) next to 1 tea at outlet a, dated an hour ago in shift, and
// returns it with the id of the bundle line. The order.paid event waits for settle.
func (r *bundlesRig) sellBundles(t *testing.T, shift uuid.UUID) (*sale, uuid.UUID) {
	t.Helper()
	return r.sellBundlesAt(t, shift, time.Now().Add(-time.Hour))
}

// sellBundlesAt is sellBundles with the sale dated at (the till's clock, as an offline sale carries it).
func (r *bundlesRig) sellBundlesAt(t *testing.T, shift uuid.UUID, when time.Time) (*sale, uuid.UUID) {
	t.Helper()
	s := r.a.sale()
	at := when.UTC().Format(time.RFC3339Nano)
	s.order["shift_id"], s.order["created_at"], s.order["closed_at"] = shift, at, at
	s.lines[0]["variant_id"], s.lines[0]["product_name"] = r.variant, "Paket Hemat"
	for _, l := range s.lines {
		l["created_at"] = at
	}
	s.payments = []map[string]any{{"id": uuid.New(), "order_id": s.id(), "method_code": "cash", "amount": 55500, "tendered": 55500, "change_due": 0, "created_at": at}}
	want(t, r.push(t, r.a, r.cashier, s), syncapi.Applied, "")
	return s, s.lines[0]["id"].(uuid.UUID)
}

func (r *bundlesRig) movements(t *testing.T, reason string) int {
	t.Helper()
	return r.count(t, r.a.biz, `select count(*) from stock_movements where business_id = $1 and reason = $2`, r.a.biz, reason)
}

func bundleCode(err error, code string) bool { return unitsCode(err, code) }

func TestBundlesSaleTakesTheComponentsAndARefundGivesThemBackInProportion(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	by := api.Actor{}
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), by); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)

	// The cashier sells the bundle like a product: one line, 2 bundles at Rp15.000, next to 1 tea.
	s := r.a.sale()
	at := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	s.order["shift_id"], s.order["created_at"], s.order["closed_at"] = shift, at, at
	s.lines[0]["variant_id"], s.lines[0]["product_name"] = r.variant, "Paket Hemat"
	for _, l := range s.lines {
		l["created_at"] = at
	}
	s.payments = []map[string]any{{"id": uuid.New(), "order_id": s.id(), "method_code": "cash", "amount": 55500, "tendered": 55500, "change_due": 0, "created_at": at}}
	want(t, r.push(t, r.a, r.cashier, s), syncapi.Applied, "")
	bundleLine, teaLine := s.lines[0]["id"].(uuid.UUID), s.lines[1]["id"].(uuid.UUID)
	_ = teaLine

	r.settle(t)
	// 2 bundles take 4 coffee and 2 tea; the tea line takes 1 more tea through the core. The bundle itself is untracked.
	if got := r.onHand(t, r.a.coffee); got != "-4" {
		t.Fatalf("coffee on hand %s, want -4", got)
	}
	if got := r.onHand(t, r.a.tea); got != "-3" {
		t.Fatalf("tea on hand %s, want -3 (2 from the bundles, 1 sold alone)", got)
	}
	if n := r.movements(t, "bundle_sale"); n != 2 {
		t.Fatalf("%d bundle_sale movements, want 2 (one per component)", n)
	}
	if n := r.movements(t, "sale"); n != 1 {
		t.Fatalf("%d core sale movements, want 1 (the tea line; the bundle is not tracked)", n)
	}
	// The sale keeps what the bundle was made of, with the cost of each component then (coffee Rp6.000, tea none).
	if n := r.count(t, r.a.biz, `select count(*) from bundles_order_lines where order_line_id = $1 and
		((component_variant_id = $2 and qty_per = 2 and unit_cost = 6000) or (component_variant_id = $3 and qty_per = 1 and unit_cost is null))`,
		bundleLine, r.a.coffee, r.a.tea); n != 2 {
		t.Fatalf("%d matching copy rows, want 2", n)
	}

	// Delivered again: nothing more is taken.
	r.exec(t, r.a.biz, `update outbox_events set published_at = null where type = 'order.paid'`)
	r.exec(t, r.a.biz, `delete from event_deliveries`)
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-4" || r.movements(t, "bundle_sale") != 2 {
		t.Fatalf("a redelivery moved stock: coffee %s", got)
	}

	// Edited later: the next sale would differ, this one does not.
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, []api.ComponentInput{{VariantID: r.a.coffee, Qty: 1}}, by); err != nil {
		t.Fatal(err)
	}

	// Refund of one bundle with "kembalikan ke stok": 2 coffee and 1 tea come back (half of the line's components).
	want(t, r.closeShift(t, r.owner, shift, 160000, ""), syncapi.Applied, "")
	today := r.open(t, r.cashier, 50000)
	want(t, r.send(t, "refund.create", r.cashier, r.supervisor, refundBody(s.id(), today, "returned", 16650,
		[]map[string]any{rline(bundleLine, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	// One without restock gives nothing back.
	damaged := refundBody(s.id(), today, "returned", 16650, []map[string]any{rline(bundleLine, "1")}, rpay("cash", 16650))
	damaged["refund"].(map[string]any)["restock"] = false
	want(t, r.send(t, "refund.create", r.cashier, r.supervisor, damaged), syncapi.Applied, "")
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-2" {
		t.Fatalf("coffee after refunds %s, want -2", got)
	}
	if got := r.onHand(t, r.a.tea); got != "-2" {
		t.Fatalf("tea after refunds %s, want -2", got)
	}
	if n := r.movements(t, "bundle_return"); n != 2 {
		t.Fatalf("%d bundle_return movements, want 2", n)
	}

	// The ledger stays append-only and its balance equals its sum (ADR-0008).
	if n := r.count(t, r.a.biz, `select count(*) from stock_balances b where on_hand <>
		(select coalesce(sum(qty_delta), 0) from stock_movements m where m.business_id = b.business_id and m.outlet_id = b.outlet_id and m.variant_id = b.variant_id)`); n != 0 {
		t.Fatalf("%d balances differ from their movements", n)
	}
	err := tenant.New(r.d.App).Tx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update bundles_order_lines set qty_per = 9`)
		return err
	})
	if err == nil {
		t.Fatal("a copy row was updated")
	}
}

func TestBundlesAdminRulesSyncEntityAndAvailability(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	by := api.Actor{}

	// Not a bundle yet.
	if _, err := r.svc.Get(ctx, r.a.biz, r.product); !bundleCode(err, "bundles_not_found") {
		t.Fatalf("plain product: %v", err)
	}
	b, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), by)
	if err != nil || len(b.Components) != 2 || b.Price != 15000 || b.CostTotal != 12000 || b.CostComplete {
		t.Fatalf("saved: %+v, %v", b, err)
	}
	// Components are tracked but nothing was counted: 0 on hand means none can be made. No cost for tea: incomplete.
	if b.Available == nil || *b.Available != 0 {
		t.Fatalf("available %v, want 0", b.Available)
	}
	r.exec(t, r.a.biz, `insert into stock_balances (business_id, outlet_id, variant_id, on_hand) values
		($1, $2, $3, 9), ($1, $2, $4, 7.5)`, r.a.biz, r.a.outlet, r.a.coffee, r.a.tea)
	b, err = r.svc.Get(ctx, r.a.biz, r.product)
	if err != nil || b.Available == nil || *b.Available != 4 { // coffee 9/2 = 4, tea 7/1 = 7
		t.Fatalf("available %v, want 4 (lowest component), err %v", b.Available, err)
	}

	bad := func(name string, product uuid.UUID, in []api.ComponentInput, code string) {
		t.Helper()
		if _, err := r.svc.Put(ctx, r.a.biz, product, in, by); !bundleCode(err, code) {
			t.Errorf("%s: %v, want %s", name, err, code)
		}
	}
	other := uuid.New()
	r.exec(t, r.a.biz, `insert into products (id, business_id, name, track_stock) values ($1, $2, 'Paket B', false)`, other, r.a.biz)
	r.exec(t, r.a.biz, `insert into product_variants (id, business_id, product_id, is_default, sku, price) values ($1, $2, $3, true, $4, 9000)`,
		uuid.New(), r.a.biz, other, "S"+uuid.NewString())
	bad("no components", r.product, nil, "bundles_invalid")
	bad("zero quantity", r.product, []api.ComponentInput{{VariantID: r.a.coffee, Qty: 0}}, "bundles_invalid")
	bad("too many of one", r.product, []api.ComponentInput{{VariantID: r.a.coffee, Qty: api.MaxQty + 1}}, "bundles_invalid")
	bad("the same variant twice", r.product, []api.ComponentInput{{VariantID: r.a.coffee, Qty: 1}, {VariantID: r.a.coffee, Qty: 1}}, "bundles_invalid")
	bad("an unknown variant", r.product, []api.ComponentInput{{VariantID: uuid.New(), Qty: 1}}, "bundles_invalid")
	bad("a variant of another business", r.product, []api.ComponentInput{{VariantID: r.b.coffee, Qty: 1}}, "bundles_invalid")
	bad("its own product", r.product, []api.ComponentInput{{VariantID: r.variant, Qty: 1}}, "bundles_invalid")
	bad("a bundle inside a bundle", other, []api.ComponentInput{{VariantID: r.variant, Qty: 1}}, "bundles_invalid")
	// A product that is a component of a live bundle cannot become a bundle itself.
	plain := mustProduct(t, r, false)
	var plainVariant uuid.UUID
	if err := tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select id from product_variants where product_id = $1`, plain).Scan(&plainVariant)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Put(ctx, r.a.biz, other, []api.ComponentInput{{VariantID: plainVariant, Qty: 1}}, by); err != nil {
		t.Fatal(err)
	}
	bad("a product that is a component", plain, []api.ComponentInput{{VariantID: r.a.coffee, Qty: 1}}, "bundles_invalid")
	if err := r.svc.Remove(ctx, r.a.biz, other, by); err != nil {
		t.Fatal(err)
	}
	bad("a tracked product", mustProduct(t, r, true), []api.ComponentInput{{VariantID: r.a.coffee, Qty: 1}}, "bundles_invalid")
	bad("an unknown product", uuid.New(), []api.ComponentInput{{VariantID: r.a.coffee, Qty: 1}}, "bundles_not_found")

	// The device sees the bundle (entity bundle, id = product) and not its cost or stock.
	devSee := func() []syncapi.Item {
		var items []syncapi.Item
		err := tenant.New(r.d.App).Tx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			items, err = bundles.BundleReader().Snapshot(ctx, tx, r.a.dev(), uuid.Nil, 50)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	items := devSee()
	if len(items) != 1 || items[0].ID != r.product || !strings.Contains(string(items[0].Data), `"qty":2`) || strings.Contains(string(items[0].Data), "cost") {
		t.Fatalf("device snapshot: %+v", items)
	}
	list, err := r.svc.List(ctx, r.a.biz)
	if err != nil || len(list) != 1 || list[0].ProductID != r.product {
		t.Fatalf("list: %+v, %v", list, err)
	}

	// Removing sends an archive to devices; the product is plain again.
	if err := r.svc.Remove(ctx, r.a.biz, r.product, by); err != nil {
		t.Fatal(err)
	}
	if got := devSee(); len(got) != 0 {
		t.Fatalf("snapshot after removal: %+v", got)
	}
	if n := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'bundle' and op = 'archive' and entity_id = $1`, r.product); n != 1 {
		t.Fatalf("%d archive changes, want 1", n)
	}
	if err := r.svc.Remove(ctx, r.a.biz, r.product, by); !bundleCode(err, "bundles_not_found") {
		t.Fatalf("removing twice: %v", err)
	}
}

func mustProduct(t *testing.T, r *bundlesRig, track bool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	r.exec(t, r.a.biz, `insert into products (id, business_id, name, track_stock) values ($1, $2, 'Biasa', $3)`, id, r.a.biz, track)
	r.exec(t, r.a.biz, `insert into product_variants (id, business_id, product_id, is_default, sku, price) values ($1, $2, $3, true, $4, 1000)`,
		uuid.New(), r.a.biz, id, "S"+uuid.NewString())
	return id
}

func TestBundlesRowsAreIsolatedByBusinessAndOffByDefault(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), api.Actor{}); err != nil {
		t.Fatal(err)
	}
	// Shop b's transaction as pos_app sees none of shop a's rows, and cannot write one for shop a.
	err := tenant.New(r.d.App).Tx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"bundles_products", "bundles_items", "bundles_order_lines", "bundles_versions", "bundles_version_items"} {
			var n int
			if err := tx.QueryRow(ctx, `select count(*) from `+table).Scan(&n); err != nil || n != 0 {
				t.Errorf("shop b sees %d rows of %s (%v)", n, table, err)
			}
		}
		if _, err := tx.Exec(ctx, `insert into bundles_products (business_id, product_id) values ($1, $2)`, r.a.biz, r.product); err == nil {
			t.Error("shop b wrote a bundle for shop a")
		}
		return errors.New("rollback")
	})
	if err == nil || err.Error() != "rollback" {
		t.Fatalf("unexpected: %v", err)
	}

	// With the module off the admin refuses and a sale takes nothing for its components (the dispatcher skips the
	// module); the setup stays for a later switch-on.
	if _, err := r.found.Modules.Disable(ctx, r.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Get(ctx, r.a.biz, r.product); !bundleCode(err, "module_not_active") {
		t.Fatalf("admin with the module off: %v", err)
	}
	shift := r.open(t, r.cashier, 100000)
	s := r.a.sale()
	s.order["shift_id"] = shift
	s.lines[0]["variant_id"] = r.variant
	s.payments[0]["shift_id"] = shift
	want(t, r.push(t, r.a, r.cashier, s), syncapi.Applied, "")
	r.settle(t)
	if n := r.movements(t, "bundle_sale"); n != 0 {
		t.Fatalf("%d bundle movements with the module off", n)
	}
}

// Rule 5 (refund): the components go back to the outlet of the sale, even when the refund is made at another outlet.
func TestBundlesRefundAtAnotherOutletRestocksTheSaleOutlet(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), api.Actor{}); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)
	s, line := r.sellBundles(t, shift)
	r.settle(t)
	want(t, r.closeShift(t, r.owner, shift, 160000, ""), syncapi.Applied, "")

	// The core refuses a refund from a device of another outlet (wrong_scope), so the row is written as a refund made at
	// the other outlet would be: the module must still return the stock to the outlet of the sale.
	refund := uuid.New()
	r.exec(t, r.a.biz, `insert into refunds (id, business_id, outlet_id, device_id, order_id, reason_code, restock, total, created_by, approved_by, created_at)
		values ($1, $2, $3, $4, $5, 'returned', true, 16650, $6, $7, now())`, refund, r.a.biz, r.a.otherOutlet, r.a.device, s.id(), r.cashier, r.supervisor)
	r.exec(t, r.a.biz, `insert into refund_lines (id, business_id, refund_id, order_line_id, qty, amount) values ($1, $2, $3, $4, 1, 16650)`,
		uuid.New(), r.a.biz, refund, line)
	r.exec(t, r.a.biz, `insert into outbox_events (id, business_id, type, occurred_at, payload) values ($1, $2, 'refund.created', now(), $3)`,
		uuid.New(), r.a.biz, `{"order_id":"`+s.id().String()+`","refund_id":"`+refund.String()+`"}`)
	r.settle(t)
	// Taken from outlet a: 4 coffee, 2 tea (+1 tea alone). One bundle back: 2 coffee, 1 tea at outlet a; b stays empty.
	if got := r.onHandAt(t, r.a.outlet, r.a.coffee); got != "-2" {
		t.Fatalf("coffee at the sale outlet %s, want -2", got)
	}
	if got := r.onHandAt(t, r.a.outlet, r.a.tea); got != "-2" {
		t.Fatalf("tea at the sale outlet %s, want -2", got)
	}
	if n := r.count(t, r.a.biz, `select count(*) from stock_movements where reason = 'bundle_return' and outlet_id = $1`, r.a.otherOutlet); n != 0 {
		t.Fatalf("%d bundle_return movements at the refund outlet, want 0", n)
	}
}

// Rule 5: a refund of half a bundle gives back half of each component, and a second partial refund of the same line
// adds its own share; nothing is returned twice.
func TestBundlesFractionalAndSecondPartialRefund(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), api.Actor{}); err != nil {
		t.Fatal(err)
	}
	shift := r.open(t, r.cashier, 100000)
	s, line := r.sellBundles(t, shift)
	r.settle(t)
	want(t, r.closeShift(t, r.owner, shift, 160000, ""), syncapi.Applied, "")
	today := r.open(t, r.cashier, 50000)

	refund := func(qty string, total int64) {
		t.Helper()
		want(t, r.send(t, "refund.create", r.cashier, r.supervisor, refundBody(s.id(), today, "returned", total,
			[]map[string]any{rline(line, qty)}, rpay("cash", total))), syncapi.Applied, "")
		r.settle(t)
	}
	refund("0.5", 8325)
	if got := r.onHand(t, r.a.coffee); got != "-3" { // -4 + 2 x 0.5
		t.Fatalf("coffee after half a bundle %s, want -3", got)
	}
	if got := r.onHand(t, r.a.tea); got != "-2.5" { // -3 + 1 x 0.5
		t.Fatalf("tea after half a bundle %s, want -2.5", got)
	}
	refund("1", 16650)
	if got := r.onHand(t, r.a.coffee); got != "-1" {
		t.Fatalf("coffee after the second refund %s, want -1", got)
	}
	if got := r.onHand(t, r.a.tea); got != "-1.5" {
		t.Fatalf("tea after the second refund %s, want -1.5", got)
	}
	if n := r.movements(t, "bundle_return"); n != 4 {
		t.Fatalf("%d bundle_return movements, want 4 (two refunds, two components)", n)
	}
}

// Rule 3: a sale paid before the bundle was edited or removed is taken with the components it had when it was paid,
// even when its event reaches the module after the change.
func TestBundlesSaleKeepsItsComponentsWhenTheBundleChangesBeforeDelivery(t *testing.T) {
	for _, how := range []string{"edited", "removed"} {
		t.Run(how, func(t *testing.T) {
			r := newBundlesRig(t)
			ctx := context.Background()
			if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), api.Actor{}); err != nil {
				t.Fatal(err)
			}
			shift := r.open(t, r.cashier, 100000)
			s, line := r.sellBundles(t, shift)
			_ = s
			// The event has not been delivered yet when the admin changes the bundle.
			if how == "edited" {
				if _, err := r.svc.Put(ctx, r.a.biz, r.product, []api.ComponentInput{{VariantID: r.a.coffee, Qty: 1}}, api.Actor{}); err != nil {
					t.Fatal(err)
				}
			} else if err := r.svc.Remove(ctx, r.a.biz, r.product, api.Actor{}); err != nil {
				t.Fatal(err)
			}
			r.settle(t)
			if got := r.onHand(t, r.a.coffee); got != "-4" {
				t.Fatalf("coffee %s, want -4 (2 per bundle as sold)", got)
			}
			if got := r.onHand(t, r.a.tea); got != "-3" {
				t.Fatalf("tea %s, want -3 (1 per bundle as sold, 1 sold alone)", got)
			}
			if n := r.count(t, r.a.biz, `select count(*) from bundles_order_lines where order_line_id = $1`, line); n != 2 {
				t.Fatalf("%d copy rows, want 2", n)
			}
		})
	}
}

// Rule 1: a product that is a live bundle cannot get "Lacak stok" back through the catalog (409); a plain product can.
func TestBundlesCatalogRefusesTrackStockOnABundleProduct(t *testing.T) {
	r := newBundlesRig(t)
	ctx := tenant.WithBusiness(context.Background(), r.a.biz)
	cat := catalog.New(tenant.New(r.d.App))
	on := catalogapi.Optional[bool]{Set: true, Value: true}
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), api.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := cat.UpdateProduct(ctx, r.product, "", catalogapi.UpdateProduct{TrackStock: on}); !bundleCode(err, "bundle_track_stock") {
		t.Fatalf("track stock on a bundle: %v", err)
	}
	if _, err := cat.UpdateProduct(ctx, mustProduct(t, r, false), "", catalogapi.UpdateProduct{TrackStock: on}); err != nil {
		t.Fatalf("track stock on a plain product: %v", err)
	}
	// Taken off, it is a plain product again.
	if err := r.svc.Remove(ctx, r.a.biz, r.product, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := cat.UpdateProduct(ctx, r.product, "", catalogapi.UpdateProduct{TrackStock: on}); err != nil {
		t.Fatalf("track stock after removal: %v", err)
	}
}

// Rule 2: a component with a recipe (fnb.recipes) is refused; a component with units (retail.units) is fine and its
// quantity is in the base unit.
func TestBundlesComponentsWithARecipeAreRefusedAndUnitsUseTheBaseUnit(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	ing := uuid.New()
	r.exec(t, r.a.biz, `insert into fnb_ingredients (id, business_id, name, unit) values ($1, $2, 'Gula', 'g')`, ing, r.a.biz)
	r.exec(t, r.a.biz, `insert into fnb_recipes (business_id, variant_id, ingredient_id, qty) values ($1, $2, $3, 10)`, r.a.biz, r.a.tea, ing)
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), api.Actor{}); !bundleCode(err, "bundles_invalid") {
		t.Fatalf("component with a recipe: %v", err)
	}
	r.exec(t, r.a.biz, `delete from fnb_recipes where business_id = $1`, r.a.biz)
	r.exec(t, r.a.biz, `insert into units_variants (business_id, variant_id, base_unit) values ($1, $2, 'pcs')`, r.a.biz, r.a.coffee)
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), api.Actor{}); err != nil {
		t.Fatalf("component with units: %v", err)
	}
	shift := r.open(t, r.cashier, 100000)
	r.sellBundles(t, shift)
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-4" {
		t.Fatalf("coffee %s, want -4 (the base unit, 2 per bundle)", got)
	}
}

// Rule 2: two saves at once that would nest (a holds b's variant, b holds a's) cannot both succeed.
func TestBundlesConcurrentSavesCannotNest(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	other := mustProduct(t, r, false)
	var otherVariant uuid.UUID
	if err := tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select id from product_variants where product_id = $1`, other).Scan(&otherVariant)
	}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = r.svc.Put(ctx, r.a.biz, r.product, []api.ComponentInput{{VariantID: otherVariant, Qty: 1}}, api.Actor{})
	}()
	go func() {
		defer wg.Done()
		_, errs[1] = r.svc.Put(ctx, r.a.biz, other, []api.ComponentInput{{VariantID: r.variant, Qty: 1}}, api.Actor{})
	}()
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("saves: %v and %v; exactly one must succeed", errs[0], errs[1])
	}
}

// Content versions: every save writes an immutable version; a sale takes the components of the version valid at its own
// created_at. A till that was offline during the edit syncs late and still takes the OLD contents; a refund gives back
// the same (the copy of that sale), not the contents of today.
func TestBundlesLateOfflineSaleAfterAnEditUsesTheVersionOfItsTime(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	by := api.Actor{}
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), by); err != nil { // v1: 2 coffee + 1 tea
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	soldAt := time.Now() // the till sold here, offline
	time.Sleep(30 * time.Millisecond)
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, []api.ComponentInput{{VariantID: r.a.coffee, Qty: 1}}, by); err != nil { // v2
		t.Fatal(err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from bundles_versions where product_id = $1 and not removed`, r.product); n != 2 {
		t.Fatalf("%d versions, want 2 (one per save)", n)
	}
	// Versions are immutable.
	for _, stmt := range []string{`update bundles_versions set removed = true`, `delete from bundles_versions`,
		`update bundles_version_items set qty = 9`, `delete from bundles_version_items`} {
		err := tenant.New(r.d.App).Tx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, stmt)
			return err
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "P0001" {
			t.Fatalf("%q: %v, want P0001", stmt, err)
		}
	}

	// The late sync: the 2-bundle sale dated before the edit reaches the server only now.
	shift := r.open(t, r.cashier, 100000)
	_, line := r.sellBundlesAt(t, shift, soldAt)
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-4" {
		t.Fatalf("coffee %s, want -4 (2 per bundle, the contents when it was sold)", got)
	}
	if got := r.onHand(t, r.a.tea); got != "-3" {
		t.Fatalf("tea %s, want -3 (1 per bundle as sold, 1 sold alone)", got)
	}

	// A refund of one bundle gives back what that sale took (2 coffee, 1 tea), though the bundle holds 1 coffee now.
	want(t, r.closeShift(t, r.owner, shift, 160000, ""), syncapi.Applied, "")
	today := r.open(t, r.cashier, 50000)
	s := r.a.sale()
	_ = s
	var orderID uuid.UUID
	if err := tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select order_id from order_lines where id = $1`, line).Scan(&orderID)
	}); err != nil {
		t.Fatal(err)
	}
	want(t, r.send(t, "refund.create", r.cashier, r.supervisor, refundBody(orderID, today, "returned", 16650,
		[]map[string]any{rline(line, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-2" {
		t.Fatalf("coffee after the refund %s, want -2 (+2 from the sale's version)", got)
	}
	if got := r.onHand(t, r.a.tea); got != "-2" {
		t.Fatalf("tea after the refund %s, want -2", got)
	}

	// A sale made after the edit takes the new contents.
	_, line2 := r.sellBundlesAt(t, today, time.Now())
	r.settle(t)
	if n := r.count(t, r.a.biz, `select count(*) from bundles_order_lines where order_line_id = $1 and qty_per = 1`, line2); n != 1 {
		t.Fatalf("a later sale has %d copy rows with the new contents, want 1", n)
	}
}

// Removing a bundle writes a closing version: a sale made before it still takes its components when delivered late; a
// sale made after takes none.
func TestBundlesRemovalIsAVersionToo(t *testing.T) {
	r := newBundlesRig(t)
	ctx := context.Background()
	if _, err := r.svc.Put(ctx, r.a.biz, r.product, r.hemat(), api.Actor{}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	soldAt := time.Now()
	time.Sleep(30 * time.Millisecond)
	if err := r.svc.Remove(ctx, r.a.biz, r.product, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from bundles_versions where product_id = $1 and removed`, r.product); n != 1 {
		t.Fatalf("%d closing versions, want 1", n)
	}
	shift := r.open(t, r.cashier, 100000)
	r.sellBundlesAt(t, shift, soldAt)
	r.settle(t)
	if got := r.onHand(t, r.a.coffee); got != "-4" {
		t.Fatalf("coffee %s, want -4 (sold before the removal)", got)
	}
	before := r.movements(t, "bundle_sale")
	r.sellBundlesAt(t, shift, time.Now())
	r.settle(t)
	if r.movements(t, "bundle_sale") != before {
		t.Fatal("a sale after the removal took components")
	}
}
