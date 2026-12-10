//go:build integration

package main

// MOD-11 (docs/specs/modules/sales-marketplace.md): shops, listing mapping (manual and by equal SKU), the debounced
// and idempotent stock push with retry, marketplace orders by signed webhook (stock movements, replay,
// cancellation), the module switch, the report, and isolation between businesses as pos_app. Real Postgres.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/marketplace"
	"pos/api/internal/modules/marketplace/api"
	"pos/api/internal/modules/marketplace/provider"
	"pos/api/internal/platform/tenant"
)

var mkSecret = []byte("test-secret-not-real")

type mkWorld struct {
	*salesWorld
	found *foundation
	svc   *marketplace.Service
	mock  *provider.Mock
	shop  uuid.UUID // a shop of business a selling from its outlet, buffer 3, fee 250 bp
	shopB uuid.UUID
	skew  atomic.Int64 // seconds the service clock runs ahead of the real one
}

func newMKWorld(t *testing.T) *mkWorld {
	t.Helper()
	s := newSalesWorld(t)
	found, err := newFoundation(tenant.New(s.d.App), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	w := &mkWorld{salesWorld: s, found: found, mock: provider.NewMock(mkSecret)}
	w.svc = marketplace.NewService(tenant.New(s.d.App), found.Modules, platform.Business{}, stock.Marketplace{}, marketplace.Options{
		Provider: w.mock, Now: func() time.Time { return time.Now().Add(time.Duration(w.skew.Load()) * time.Second) },
	})
	for _, sh := range []tenantShop{s.a, s.b} {
		w.exec(t, sh.biz, `update products set track_stock = true where business_id = $1`, sh.biz)
		w.exec(t, sh.biz, `update product_variants set sku = 'KOPI-001' where id = $1`, sh.coffee)
		w.exec(t, sh.biz, `update product_variants set sku = 'TEH-001' where id = $1`, sh.tea)
	}
	ctx := context.Background()
	w.shop, w.shopB = uuid.New(), uuid.New()
	if _, err := w.svc.ConnectShop(ctx, s.a.biz, api.ShopInput{ID: w.shop, Name: "Toko A", ShopRef: "toko-a", OutletID: s.a.outlet, BufferQty: 3, FeeBP: 250}, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	// Business b claims the same reference: it is only a claim.
	if _, err := w.svc.ConnectShop(ctx, s.b.biz, api.ShopInput{ID: w.shopB, Name: "Toko B", ShopRef: "toko-a", OutletID: s.b.outlet}, api.Actor{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if !t.Failed() {
			settle(t, found, s.d.Owner, s.a.biz, s.b.biz)
		}
	})
	return w
}

func (w *mkWorld) advance(sec int64) { w.skew.Add(sec) }

func (w *mkWorld) stockIn(t *testing.T, sh tenantShop, variant uuid.UUID, qty string) {
	t.Helper()
	reason := stockapi.AdjustReceived
	if qty[0] == '-' {
		reason = stockapi.AdjustCorrection
	}
	_, err := stock.New(tenant.New(w.d.App)).Adjust(context.Background(), sh.biz, stockapi.Adjustment{
		ID: uuid.New(), OutletID: sh.outlet, VariantID: variant, QtyDelta: qty, Reason: reason,
	}, stockapi.Actor{})
	if err != nil {
		t.Fatal(err)
	}
}

func (w *mkWorld) listing(t *testing.T, shop uuid.UUID, ref, sku string, variant *uuid.UUID) api.Listing {
	t.Helper()
	ctx := context.Background()
	l, err := w.svc.AddListing(ctx, w.a.biz, shop, api.ListingInput{ID: uuid.New(), ListingRef: ref, Title: "Item " + ref, SKU: sku})
	if err != nil {
		t.Fatal(err)
	}
	if variant != nil {
		if l, err = w.svc.MapListing(ctx, w.a.biz, l.ID, variant); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func (w *mkWorld) onHand(t *testing.T, sh tenantShop, variant uuid.UUID) string {
	t.Helper()
	var s string
	err := tenant.New(w.d.App).ReadTx(context.Background(), sh.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select coalesce((select on_hand::text from stock_balances where outlet_id = $1 and variant_id = $2), '0')`, sh.outlet, variant).Scan(&s)
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (w *mkWorld) worker(t *testing.T) int {
	t.Helper()
	n, err := w.svc.RunWorker(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (w *mkWorld) hook(t *testing.T, shop uuid.UUID, ref string, n provider.MockNotification, at time.Time) (http.Header, []byte) {
	t.Helper()
	n.ShopRef = ref
	n.ConnectCode = w.mock.ConnectCode(shop, ref)
	if n.OccurredAt.IsZero() {
		n.OccurredAt = time.Now().UTC()
	}
	body, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, w.mock.Sign(body, at))
	return h, body
}

func (w *mkWorld) order(t *testing.T, event, ref string, lines ...provider.Line) error {
	t.Helper()
	h, body := w.hook(t, w.shop, "toko-a", provider.MockNotification{EventID: event, Type: provider.EventOrderCreated, OrderRef: ref, Lines: lines}, time.Now())
	return w.svc.HandleWebhook(context.Background(), "mock", h, body)
}

func (w *mkWorld) cancel(t *testing.T, event, ref string) error {
	t.Helper()
	h, body := w.hook(t, w.shop, "toko-a", provider.MockNotification{EventID: event, Type: provider.EventOrderCancelled, OrderRef: ref}, time.Now())
	return w.svc.HandleWebhook(context.Background(), "mock", h, body)
}

func (w *mkWorld) movements(t *testing.T, sh tenantShop, reason string) int {
	t.Helper()
	return w.count(t, sh.biz, `select count(*) from stock_movements where reason = $1`, reason)
}

func TestMarketplaceMappingAndSuggestion(t *testing.T) {
	w := newMKWorld(t)
	ctx := context.Background()
	imp, err := w.svc.ImportListings(ctx, w.a.biz, w.shop)
	if err != nil || imp.Added != 2 || imp.Mapped != 2 {
		t.Fatalf("import: %+v %v (the mock lists each tracked variant and maps equal SKUs)", imp, err)
	}
	if again, _ := w.svc.ImportListings(ctx, w.a.biz, w.shop); again.Added != 0 {
		t.Fatalf("import twice added %d listings", again.Added)
	}
	ls, err := w.svc.Listings(ctx, w.a.biz, w.shop)
	if err != nil || len(ls) != 2 || ls[0].Variant == nil {
		t.Fatalf("listings: %+v %v", ls, err)
	}

	// A hand-typed listing with the SKU of a variant that no listing uses yet gets a suggestion, then auto-map.
	w.exec(t, w.a.biz, `insert into product_variants (id, business_id, product_id, sku, price)
		select gen_random_uuid(), business_id, product_id, 'MIE-001', 9000 from product_variants where id = $1`, w.a.coffee)
	l := w.listing(t, w.shop, "X-MIE", "mie-001", nil)
	ls, _ = w.svc.Listings(ctx, w.a.biz, w.shop)
	var got *api.Listing
	for i := range ls {
		if ls[i].ID == l.ID {
			got = &ls[i]
		}
	}
	if got == nil || got.Variant != nil || got.Suggestion == nil || got.Suggestion.SKU != "mie-001" {
		t.Fatalf("expected an equal-SKU suggestion (any letter case): %+v", got)
	}
	if n, err := w.svc.AutoMap(ctx, w.a.biz, w.shop); err != nil || n != 1 {
		t.Fatalf("auto map: %d %v", n, err)
	}
	// One variant, one listing per shop.
	dup := w.listing(t, w.shop, "X-DUP", "", nil)
	if _, err := w.svc.MapListing(ctx, w.a.biz, dup.ID, &w.a.coffee); code(err) != "variant_already_mapped" {
		t.Fatalf("second listing on the same variant: %v", err)
	}
	// Unmapping works; a variant of another business does not.
	if l, err = w.svc.MapListing(ctx, w.a.biz, dup.ID, nil); err != nil || l.Variant != nil {
		t.Fatalf("unmap: %v", err)
	}
	if _, err := w.svc.MapListing(ctx, w.a.biz, dup.ID, &w.b.coffee); code(err) != "marketplace_invalid" {
		t.Fatalf("variant of another business: %v", err)
	}
}

func TestMarketplacePushIsDebouncedAndIdempotent(t *testing.T) {
	w := newMKWorld(t)
	ctx := context.Background()
	l := w.listing(t, w.shop, "MP-KOPI", "", &w.a.coffee)
	settle(t, w.found, w.d.Owner, w.a.biz)
	w.mock.Reset()
	w.exec(t, w.a.biz, `delete from marketplace_push_jobs`) // the mapping queued one; start clean

	// Three stock changes become one job (merged by listing) and one push of on hand minus the buffer.
	w.stockIn(t, w.a, w.a.coffee, "20")
	w.stockIn(t, w.a, w.a.coffee, "5")
	w.stockIn(t, w.a, w.a.coffee, "-2.5")
	settle(t, w.found, w.d.Owner, w.a.biz)
	if n := w.count(t, w.a.biz, `select count(*) from marketplace_push_jobs where listing_id = $1`, l.ID); n != 1 {
		t.Fatalf("%d jobs for one listing, want 1 (debounce)", n)
	}
	if n := w.worker(t); n != 0 {
		t.Fatalf("pushed %d before the debounce ended", n)
	}
	w.advance(10)
	if n := w.worker(t); n != 1 {
		t.Fatalf("pushed %d after the debounce, want 1", n)
	}
	pushes := w.mock.Pushes()
	if len(pushes) != 1 || pushes[0].Qty != 19 || pushes[0].ListingRef != "MP-KOPI" || pushes[0].ShopRef != "toko-a" {
		t.Fatalf("pushes %+v: want one of 22.5 on hand floored to 22 minus buffer 3 = 19", pushes)
	}
	if n := w.count(t, w.a.biz, `select count(*) from marketplace_push_jobs`); n != 0 {
		t.Fatalf("%d jobs left after a good push", n)
	}
	if n := w.worker(t); n != 0 {
		t.Fatalf("a second pass pushed %d", n)
	}

	// Same quantity again (a movement that nets to the same whole units): skipped, the marketplace is not told twice.
	w.stockIn(t, w.a, w.a.coffee, "0.25")
	settle(t, w.found, w.d.Owner, w.a.biz)
	w.advance(10)
	w.worker(t)
	if len(w.mock.Pushes()) != 1 {
		t.Fatalf("pushed the same quantity twice: %+v", w.mock.Pushes())
	}
	if n := w.count(t, w.a.biz, `select count(*) from marketplace_push_log where status = 'skipped'`); n != 1 {
		t.Fatalf("%d skipped log rows, want 1", n)
	}
	// A manual push sends it anyway, with its own key.
	if _, err := w.svc.PushNow(ctx, w.a.biz, l.ID); err != nil {
		t.Fatal(err)
	}
	w.advance(1)
	if w.worker(t) != 1 || len(w.mock.Pushes()) != 2 || w.mock.Pushes()[0].IdempotencyKey == w.mock.Pushes()[1].IdempotencyKey {
		t.Fatalf("manual push: %+v", w.mock.Pushes())
	}
	got, _ := w.svc.Listings(ctx, w.a.biz, w.shop)
	if got[0].PushStatus != api.PushOK || got[0].LastQty == nil || *got[0].LastQty != 19 {
		t.Fatalf("listing status %+v", got[0])
	}
	// A stock never goes below zero on the marketplace.
	w.stockIn(t, w.a, w.a.coffee, "-100")
	settle(t, w.found, w.d.Owner, w.a.biz)
	w.advance(10)
	w.worker(t)
	if p := w.mock.Pushes(); p[len(p)-1].Qty != 0 {
		t.Fatalf("negative stock pushed %d", p[len(p)-1].Qty)
	}
}

func TestMarketplacePushRetriesWithBackoffAndGivesUp(t *testing.T) {
	w := newMKWorld(t)
	ctx := context.Background()
	flaky := w.listing(t, w.shop, "FAIL-1", "", &w.a.coffee)
	closed := w.listing(t, w.shop, "REJECT-1", "", &w.a.tea)
	w.stockIn(t, w.a, w.a.coffee, "10")
	w.stockIn(t, w.a, w.a.tea, "10")
	settle(t, w.found, w.d.Owner, w.a.biz)
	w.advance(10)
	w.worker(t)

	// The refused one stops at once; the flaky one waits for its backoff.
	var dead bool
	var attempts int
	row := func(id uuid.UUID) {
		_ = tenant.New(w.d.App).ReadTx(ctx, w.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select dead, attempts from marketplace_push_jobs where listing_id = $1`, id).Scan(&dead, &attempts)
		})
	}
	row(closed.ID)
	if !dead {
		t.Fatalf("a refused push should stop at once")
	}
	row(flaky.ID)
	if dead || attempts != 1 {
		t.Fatalf("flaky job: dead=%v attempts=%d", dead, attempts)
	}
	if w.worker(t); w.count(t, w.a.biz, `select count(*) from marketplace_push_log where listing_id = $1`, flaky.ID) != 1 {
		t.Fatalf("a retry ran before its backoff")
	}
	for i := 0; i < 10; i++ {
		w.advance(20 * 60) // past the longest backoff
		w.worker(t)
	}
	row(flaky.ID)
	if !dead || attempts != marketplace.MaxAttempts {
		t.Fatalf("flaky job after many tries: dead=%v attempts=%d", dead, attempts)
	}
	if n := w.count(t, w.a.biz, `select count(distinct idempotency_key) from marketplace_push_log where listing_id = $1 and status = 'failed'`, flaky.ID); n != 1 {
		t.Fatalf("a retry of one job changed its idempotency key (%d keys)", n)
	}
	ls, _ := w.svc.Listings(ctx, w.a.biz, w.shop)
	for _, l := range ls {
		if l.PushStatus != api.PushFailed || l.LastError == nil || !l.Dead {
			t.Fatalf("listing %s should show a failed, dead sync: %+v", l.ListingRef, l)
		}
	}
	if len(w.mock.Pushes()) != 0 {
		t.Fatalf("the provider took %d pushes it should have refused", len(w.mock.Pushes()))
	}
	// A manual push revives a dead job.
	if _, err := w.svc.PushNow(ctx, w.a.biz, flaky.ID); err != nil {
		t.Fatal(err)
	}
	row(flaky.ID)
	if dead || attempts != 0 {
		t.Fatalf("manual push did not revive the job: dead=%v attempts=%d", dead, attempts)
	}
}

func TestMarketplaceOrdersMoveStockOnce(t *testing.T) {
	w := newMKWorld(t)
	ctx := context.Background()
	w.listing(t, w.shop, "MP-KOPI", "KOPI-001", &w.a.coffee)
	w.stockIn(t, w.a, w.a.coffee, "10")
	posOrders := w.count(t, w.a.biz, `select count(*) from orders`)

	line := provider.Line{ListingRef: "MP-KOPI", Name: "Kopi", Qty: 3, UnitPrice: 15_000}
	if err := w.order(t, "e1", "INV-1", line); err != nil {
		t.Fatal(err)
	}
	if got := w.onHand(t, w.a, w.a.coffee); got != "7.000" {
		t.Fatalf("on hand %s after a marketplace sale of 3 from 10", got)
	}
	if w.movements(t, w.a, "marketplace_sale") != 1 {
		t.Fatalf("want one marketplace_sale movement")
	}
	// Replay of the same event, and the same order under a new event id: nothing more.
	for _, ev := range []string{"e1", "e1-again"} {
		if err := w.order(t, ev, "INV-1", line); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.onHand(t, w.a, w.a.coffee); got != "7.000" || w.movements(t, w.a, "marketplace_sale") != 1 {
		t.Fatalf("replay moved stock again: %s", got)
	}
	if n := w.count(t, w.a.biz, `select count(*) from orders`); n != posOrders {
		t.Fatalf("a marketplace order created %d POS orders", n-posOrders)
	}

	// A line of a listing nobody mapped: the listing appears, the order is flagged, stock is untouched.
	if err := w.order(t, "e2", "INV-2", provider.Line{ListingRef: "MP-NEW", SKU: "NEW-1", Name: "Barang baru", Qty: 2, UnitPrice: 5_000}); err != nil {
		t.Fatal(err)
	}
	if w.movements(t, w.a, "marketplace_sale") != 1 {
		t.Fatalf("an unmapped line moved stock")
	}
	orders, _, err := w.svc.Orders(ctx, w.a.biz, api.OrderQuery{})
	if err != nil || len(orders) != 2 {
		t.Fatalf("orders: %d %v", len(orders), err)
	}
	for _, o := range orders {
		if o.ExternalRef == "INV-2" && o.UnmappedLines != 1 {
			t.Fatalf("INV-2 unmapped lines %d", o.UnmappedLines)
		}
	}

	// Cancellation returns the stock once (append-only: a new movement, the sale stays).
	if err := w.cancel(t, "c1", "INV-1"); err != nil {
		t.Fatal(err)
	}
	if err := w.cancel(t, "c1-again", "INV-1"); err != nil {
		t.Fatal(err)
	}
	if got := w.onHand(t, w.a, w.a.coffee); got != "10.000" {
		t.Fatalf("on hand %s after the cancellation, want 10", got)
	}
	if w.movements(t, w.a, "marketplace_sale") != 1 || w.movements(t, w.a, "marketplace_return") != 1 {
		t.Fatalf("want one sale and one return movement")
	}
	// A cancellation before its order is refused with a retryable answer and leaves no event row, so the provider's
	// retry (same event id) works once the order is there.
	if err := w.cancel(t, "c-early", "LATER"); code(err) != "order_not_seen" {
		t.Fatalf("early cancel: %v", err)
	}
	if err := w.order(t, "e-later", "LATER", provider.Line{ListingRef: "MP-KOPI", Name: "Kopi", Qty: 1, UnitPrice: 15_000}); err != nil {
		t.Fatal(err)
	}
	if err := w.cancel(t, "c-early", "LATER"); err != nil {
		t.Fatalf("retry of the early cancel: %v", err)
	}
	if got := w.count(t, w.a.biz, `select count(*) from marketplace_orders where status = 'cancelled'`); got != 2 {
		t.Fatalf("%d cancelled orders after the retried cancel, want 2", got)
	}
	if got := w.count(t, w.a.biz, `select count(*) from marketplace_orders where status = 'cancelled'`); got != 2 {
		t.Fatalf("%d cancelled orders", got)
	}

	// The report: active orders only in gross, the owner's 250 bp rounded half up per order.
	today := time.Now().Format("2006-01-02")
	rep, err := w.svc.Report(ctx, w.a.biz, today, today, nil)
	if err != nil || len(rep.Rows) != 1 {
		t.Fatalf("report: %+v %v", rep, err)
	}
	r := rep.Rows[0]
	if r.OrderCount != 1 || r.Gross != 10_000 || r.CancelledCount != 2 || r.CancelledTotal != 60_000 || r.FeeEstimate != 250 || r.Net != 9_750 {
		t.Fatalf("report row %+v", r)
	}
}

func TestMarketplaceWebhookSignatureAndOwnership(t *testing.T) {
	w := newMKWorld(t)
	ctx := context.Background()
	w.listing(t, w.shop, "MP-KOPI", "", &w.a.coffee)
	n := provider.MockNotification{EventID: "s1", Type: provider.EventOrderCreated, OrderRef: "INV-S", Lines: []provider.Line{{ListingRef: "MP-KOPI", Name: "Kopi", Qty: 1, UnitPrice: 1}}}

	h, body := w.hook(t, w.shop, "toko-a", n, time.Now())
	h.Set(provider.MockSignatureHeader, "t=1,v1=00")
	if err := w.svc.HandleWebhook(ctx, "mock", h, body); code(err) != "invalid_signature" {
		t.Fatalf("bad signature: %v", err)
	}
	h, body = w.hook(t, w.shop, "toko-a", n, time.Now().Add(-10*time.Minute))
	if err := w.svc.HandleWebhook(ctx, "mock", h, body); code(err) != "invalid_signature" {
		t.Fatalf("stale signature (replay later): %v", err)
	}
	h, body = w.hook(t, w.shop, "toko-a", n, time.Now())
	h2 := h.Clone()
	if err := w.svc.HandleWebhook(ctx, "other", h2, body); code(err) != "provider_off" {
		t.Fatalf("unknown provider: %v", err)
	}
	// Right signature, but the connect code of someone else's shop: the same answer as an unknown shop.
	wrong := n
	wrong.ShopRef, wrong.ConnectCode = "toko-a", w.mock.ConnectCode(uuid.New(), "toko-a")
	raw, _ := json.Marshal(wrong)
	hh := http.Header{}
	hh.Set(provider.MockSignatureHeader, w.mock.Sign(raw, time.Now()))
	if err := w.svc.HandleWebhook(ctx, "mock", hh, raw); code(err) != "unknown_shop" {
		t.Fatalf("wrong connect code: %v", err)
	}
	if err := w.svc.HandleWebhook(ctx, "mock", h, body); err != nil {
		t.Fatal(err)
	}
	if w.count(t, w.a.biz, `select count(*) from marketplace_orders where business_id = $1`, w.a.biz) != 1 || w.count(t, w.b.biz, `select count(*) from marketplace_orders where business_id = $1`, w.b.biz) != 0 {
		t.Fatalf("the order landed in the wrong business: a=%d b=%d", w.count(t, w.a.biz, `select count(*) from marketplace_orders where business_id = $1`, w.a.biz), w.count(t, w.b.biz, `select count(*) from marketplace_orders where business_id = $1`, w.b.biz))
	}
	// Business b typed the same reference but has its own code: its order goes to b only.
	hb, bb := w.hook(t, w.shopB, "toko-a", provider.MockNotification{EventID: "s2", Type: provider.EventOrderCreated, OrderRef: "INV-B",
		Lines: []provider.Line{{ListingRef: "X", Name: "x", Qty: 1, UnitPrice: 1}}}, time.Now())
	if err := w.svc.HandleWebhook(ctx, "mock", hb, bb); err != nil {
		t.Fatal(err)
	}
	if w.count(t, w.b.biz, `select count(*) from marketplace_orders where business_id = $1`, w.b.biz) != 1 || w.count(t, w.a.biz, `select count(*) from marketplace_orders where business_id = $1`, w.a.biz) != 1 {
		t.Fatalf("shared reference mixed the businesses up")
	}
}

func TestMarketplaceModuleOff(t *testing.T) {
	w := newMKWorld(t)
	ctx := context.Background()
	l := w.listing(t, w.shop, "MP-KOPI", "", &w.a.coffee)
	w.stockIn(t, w.a, w.a.coffee, "10")
	settle(t, w.found, w.d.Owner, w.a.biz)
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Shops(ctx, w.a.biz, false); code(err) != "module_not_active" {
		t.Fatalf("shops with the module off: %v", err)
	}
	if _, err := w.svc.PushNow(ctx, w.a.biz, l.ID); code(err) != "module_not_active" {
		t.Fatalf("push with the module off: %v", err)
	}
	if err := w.order(t, "off1", "INV-OFF", provider.Line{ListingRef: "MP-KOPI", Name: "Kopi", Qty: 1, UnitPrice: 1}); code(err) != "unknown_shop" {
		t.Fatalf("webhook with the module off: %v", err)
	}
	w.advance(10)
	w.mock.Reset()
	if w.worker(t) != 0 || len(w.mock.Pushes()) != 0 {
		t.Fatalf("the worker pushed for a business with the module off")
	}
	// Data stays: switching on again brings the shop back.
	if _, err := w.found.Modules.Enable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if shops, err := w.svc.Shops(ctx, w.a.biz, false); err != nil || len(shops) != 1 {
		t.Fatalf("shops after switching on: %v %v", shops, err)
	}
}

func TestMarketplaceIsIsolatedBetweenBusinesses(t *testing.T) {
	w := newMKWorld(t)
	ctx := context.Background()
	l := w.listing(t, w.shop, "MP-KOPI", "", &w.a.coffee)
	w.stockIn(t, w.a, w.a.coffee, "10")
	if err := w.order(t, "iso1", "INV-ISO", provider.Line{ListingRef: "MP-KOPI", Name: "Kopi", Qty: 1, UnitPrice: 1}); err != nil {
		t.Fatal(err)
	}
	if err := tenant.New(w.d.App).ReadTx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		for _, tbl := range []string{"marketplace_listings", "marketplace_push_jobs", "marketplace_push_log", "marketplace_orders", "marketplace_order_lines", "marketplace_webhook_events"} {
			var n int
			if err := tx.QueryRow(ctx, `select count(*) from `+tbl).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("business b reads %d rows of %s of business a", n, tbl)
			}
		}
		var shops int
		if err := tx.QueryRow(ctx, `select count(*) from marketplace_shops where id <> $1`, w.shopB).Scan(&shops); err != nil {
			return err
		}
		if shops != 0 {
			t.Errorf("business b reads %d shops of business a", shops)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.MapListing(ctx, w.b.biz, l.ID, nil); code(err) != "listing_not_found" {
		t.Fatalf("business b mapped a listing of business a: %v", err)
	}
	if _, err := w.svc.PushNow(ctx, w.b.biz, l.ID); code(err) != "listing_not_found" {
		t.Fatalf("business b pushed a listing of business a: %v", err)
	}
	if _, err := w.svc.Listings(ctx, w.b.biz, w.shop); code(err) != "shop_not_found" {
		t.Fatalf("business b listed the listings of a shop of business a: %v", err)
	}
}

// A quantity that goes 5, 4, 5 must be pushed three times with three different keys: a key that came back would be
// ignored by a provider that already saw it, leaving the marketplace on 4.
func TestMarketplacePushKeyNeverComesBack(t *testing.T) {
	w := newMKWorld(t)
	w.listing(t, w.shop, "MP-KOPI", "", &w.a.coffee)
	settle(t, w.found, w.d.Owner, w.a.biz)
	w.exec(t, w.a.biz, `delete from marketplace_push_jobs`)
	w.mock.Reset()
	push := func(delta string) {
		w.stockIn(t, w.a, w.a.coffee, delta)
		settle(t, w.found, w.d.Owner, w.a.biz)
		w.advance(10)
		if n := w.worker(t); n != 1 {
			t.Fatalf("pushed %d after %s", n, delta)
		}
	}
	push("8")  // 8 on hand minus the buffer of 3 = 5
	push("-1") // 4
	push("1")  // 5 again
	ps := w.mock.Pushes()
	if len(ps) != 3 || ps[0].Qty != 5 || ps[1].Qty != 4 || ps[2].Qty != 5 {
		t.Fatalf("pushes %+v, want 5, 4, 5", ps)
	}
	if ps[0].IdempotencyKey == ps[2].IdempotencyKey || ps[0].IdempotencyKey == ps[1].IdempotencyKey || ps[1].IdempotencyKey == ps[2].IdempotencyKey {
		t.Fatalf("a key was used twice: %+v", ps)
	}
	if n := w.count(t, w.a.biz, `select count(*) from marketplace_push_log where status = 'ok'`); n != 3 {
		t.Fatalf("%d ok log rows, want 3", n)
	}
}

// The provider's own timestamp is not trusted: a date far in the past or the future becomes now.
func TestMarketplaceOccurredAtIsBounded(t *testing.T) {
	w := newMKWorld(t)
	w.listing(t, w.shop, "MP-KOPI", "", &w.a.coffee)
	for i, at := range []time.Time{time.Now().AddDate(0, 0, 40), time.Now().AddDate(-3, 0, 0)} {
		n := provider.MockNotification{EventID: fmt.Sprintf("t%d", i), Type: provider.EventOrderCreated, OrderRef: fmt.Sprintf("T-%d", i), OccurredAt: at,
			Lines: []provider.Line{{ListingRef: "MP-KOPI", Name: "Kopi", Qty: 1, UnitPrice: 1000}}}
		h, body := w.hook(t, w.shop, "toko-a", n, time.Now())
		if err := w.svc.HandleWebhook(context.Background(), "mock", h, body); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.count(t, w.a.biz, `select count(*) from marketplace_orders where business_id = $1 and abs(extract(epoch from now() - ordered_at)) < 600`, w.a.biz); n != 2 {
		t.Fatalf("%d orders have a believable date, want 2", n)
	}
}
