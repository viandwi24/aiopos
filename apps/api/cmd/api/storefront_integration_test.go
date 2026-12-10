//go:build integration

package main

// PAR-18 (docs/specs/modules/sales-storefront.md): the public shop, prices read from the catalog, sold-out products,
// QRIS through the mock provider and the signed webhook path, the mock courier, the owner's order moves (forward only),
// the link to the cashier's open bill through core sync, personal data (never on a device, not in logs, blanked after
// the retention), the module switch, isolation between shops and rate limits. Real Postgres.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/payments"
	"pos/api/internal/core/payments/provider"
	platformcore "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	apihttp "pos/api/internal/http"
	"pos/api/internal/modules/bundles"
	bundlesapi "pos/api/internal/modules/bundles/api"
	"pos/api/internal/modules/storefront"
	"pos/api/internal/modules/storefront/api"
	sfprovider "pos/api/internal/modules/storefront/provider"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/storage"
	"pos/api/internal/platform/tenant"
)

type storeWorld struct {
	*salesWorld
	found *foundation
	svc   *storefront.Service
	mock  *sfprovider.Mock
	// intents is the payment service the module and the webhook path share.
	intents *payments.IntentService
	clock   *qrisClock
	// product ids of shop a's coffee and tea, and a product with no stock
	coffeeP, teaP, soldOutP, soldOutV uuid.UUID
}

func newStoreWorld(t *testing.T) *storeWorld {
	t.Helper()
	w := newSalesWorld(t)
	registerSyncEntities(w.svc)
	found, err := newFoundation(tenant.New(w.d.App), nil)
	if err != nil {
		t.Fatal(err)
	}
	registerStorefrontSync(w.svc, found.Modules)
	clock := &qrisClock{}
	run := tenant.New(w.d.App)
	intents := payments.NewIntents(run, payments.IntentOptions{Now: clock.now, Provider: provider.Mock{Secret: []byte(qrisSecret), Now: clock.now}, Simulator: true})
	enableQRIS(t, w, w.a)
	mock := sfprovider.NewMock([]byte("storefront-mock-secret-0123456789"))
	sw := &storeWorld{salesWorld: w, found: found, mock: mock, intents: intents, clock: clock,
		svc: storefront.NewService(run, found.Modules, clock.now, storefront.WithPayments(intents, intents, platformcore.NewSettings(run)), storefront.WithCourier(mock), storefront.WithBundles(bundles.ComponentsAt))}
	w.exec(t, w.a.biz, `update products set track_stock = false where business_id = $1`, w.a.biz)
	w.exec(t, w.a.biz, `update business_settings set tax_rate_bp = 1100, tax_inclusive = false, rounding_mode = 'none' where business_id = $1`, w.a.biz)
	sw.coffeeP, sw.teaP = sw.productOf(t, w.a.biz, w.a.coffee), sw.productOf(t, w.a.biz, w.a.tea)
	// A product that tracks stock and has none.
	sw.soldOutP, sw.soldOutV = uuid.New(), uuid.New()
	w.exec(t, w.a.biz, `insert into products (id, business_id, name, track_stock) values ($1, $2, 'Habis', true)`, sw.soldOutP, w.a.biz)
	w.exec(t, w.a.biz, `insert into product_variants (id, business_id, product_id, is_default, sku, price, cost) values ($1, $2, $3, true, 'HB-1', 9000, 4000)`, sw.soldOutV, w.a.biz, sw.soldOutP)
	return sw
}

func (w *storeWorld) productOf(t *testing.T, biz, variant uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	tx, err := w.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var id uuid.UUID
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `select product_id from product_variants where id = $1`, variant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// execErr runs a statement as the table owner and returns its error (the triggers fire for the owner too).
func (w *storeWorld) execErr(biz uuid.UUID, q string, args ...any) error {
	ctx := context.Background()
	tx, err := w.d.Owner.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, q, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func base64Token() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// scan reads one value as the table owner inside the business.
func (w *storeWorld) scan(t *testing.T, biz uuid.UUID, q string, dst any, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := w.d.Owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "select set_config('app.business_id', $1, true)", biz.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, q, args...).Scan(dst); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// setup turns shop a on with every method and lists coffee and tea.
func (w *storeWorld) setup(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := w.svc.PutSettings(ctx, w.a.biz, api.Settings{
		Slug: "kopi-a", OutletID: w.a.outlet, Enabled: true, Accepting: true, StoreName: "Kopi A", PayQRIS: true, PayTransfer: true, PayCOD: true,
		TransferInfo: "BCA 000 a.n. Kopi A (contoh)", ShipPickup: true, ShipCourier: true, ShipOwn: true, OriginCity: "Bandung",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.AddRate(ctx, w.a.biz, "Bandung", 12000, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []uuid.UUID{w.coffeeP, w.teaP, w.soldOutP} {
		if err := w.svc.SetProduct(ctx, w.a.biz, p, api.CatalogPatch{Listed: true, WeightG: 500}); err != nil {
			t.Fatal(err)
		}
	}
}

func (w *storeWorld) order(lines ...api.QuoteLine) api.NewOrder {
	return api.NewOrder{ID: uuid.Must(uuid.NewV7()), Token: base64Token(), PayMethod: api.PayQRIS,
		Quote: api.QuoteInput{Lines: lines, Fulfillment: api.FulfillCourier},
		Buyer: api.Buyer{Recipient: "Budi Santoso", Phone: "081234567890", Address: "Jl. Mawar 12 RT 3", City: "Bandung"}}
}

func TestStorefrontCheckoutFromQRISToClosedBill(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)

	shop, err := w.svc.Shop(ctx, "kopi-a")
	if err != nil || !shop.Accepting || len(shop.Products) != 2 || !shop.Methods.PayQRIS || !shop.Methods.CourierSample {
		t.Fatalf("shop %+v %v", shop, err)
	}
	raw, _ := json.Marshal(shop)
	for _, bad := range []string{"cost", "sku", "on_hand"} {
		if strings.Contains(strings.ToLower(string(raw)), bad) {
			t.Fatalf("the shop exposes %q: %s", bad, raw)
		}
	}
	for _, p := range shop.Products {
		if p.ID == w.soldOutP && p.Variants[0].InStock {
			t.Fatal("a product with no stock is shown as available")
		}
	}

	// 2 coffee (Rp15.000) and 1 tea (Rp20.000) = Rp50.000, tax 11% as the business set, computed by the server.
	lines := []api.QuoteLine{{VariantID: w.a.coffee, Qty: 2}, {VariantID: w.a.tea, Qty: 1}}
	q, err := w.svc.Quote(ctx, "kopi-a", api.QuoteInput{Lines: lines, Fulfillment: api.FulfillCourier, City: "Bandung", Service: sfprovider.MockServiceFast})
	if err != nil || q.Subtotal != 50000 || q.Tax != 5500 || q.GoodsTotal != 55500 || q.WeightG != 1500 {
		t.Fatalf("quote %+v %v", q, err)
	}
	var sample, own, pickup int
	for _, o := range q.Options {
		switch {
		case o.Fulfillment == api.FulfillCourier && o.Sample && strings.Contains(o.Name, "contoh"):
			sample++
		case o.Fulfillment == api.FulfillOwnCourier && o.Fee == 12000:
			own++
		case o.Fulfillment == api.FulfillPickup:
			pickup++
		}
	}
	if sample != 2 || own != 1 || pickup != 1 || q.ShippingFee <= 0 || q.Total != q.GoodsTotal+q.ShippingFee {
		t.Fatalf("options %+v fee %d", q.Options, q.ShippingFee)
	}

	in := w.order(lines...)
	in.Quote.Fulfillment, in.Quote.City = api.FulfillPickup, "Bandung"
	got, err := w.svc.Place(ctx, "kopi-a", in)
	if err != nil || got.Status != api.StatusAwaitingPayment || got.GoodsTotal != 55500 || got.Payment.Status != api.PaymentAwaiting ||
		!strings.HasPrefix(got.Payment.QRPayload, "MOCK-QRIS|") || !got.Payment.Simulator || got.ShippingFee != 0 || got.Total != 55500 {
		t.Fatalf("place %+v %v", got, err)
	}
	// A retry with the same id and token is the same order; the same id with another token is refused.
	if again, err := w.svc.Place(ctx, "kopi-a", in); err != nil || again.Code != got.Code {
		t.Fatalf("retry %+v %v", again, err)
	}
	other := in
	other.Token = base64Token()
	if _, err := w.svc.Place(ctx, "kopi-a", other); err == nil {
		t.Fatal("a reused id with another token was accepted")
	}
	// What the buyer reads back never has his data.
	raw, _ = json.Marshal(got)
	for _, pii := range []string{"Budi", "081234567890", "Mawar"} {
		if strings.Contains(string(raw), pii) {
			t.Fatalf("tracking exposes %q: %s", pii, raw)
		}
	}
	// Not confirmed yet: the till does not see it.
	if w.pulledStore(t)[got.ID] != nil {
		t.Fatal("an unpaid order is pulled by the till")
	}
	if n := w.count(t, w.a.biz, `select count(*) from storefront_orders where token_hash = $1`, in.Token); n != 0 { // the hash is stored, never the token
		t.Fatal("the token itself is stored")
	}

	paid, err := w.svc.SimulatePay(ctx, in.Token)
	if err != nil || paid.Status != api.StatusConfirmed || paid.Payment.Status != api.PaymentPaid || paid.Payment.QRPayload != "" {
		t.Fatalf("paid %+v %v", paid, err)
	}
	var billID uuid.UUID
	w.scan(t, w.a.biz, `select bill_id from storefront_orders where id = $1`, &billID, got.ID)

	// The till pulls it, without any buyer data.
	pulled := w.pulledStore(t)[got.ID]
	if pulled == nil || pulled.BillID != billID || pulled.GoodsTotal != 55500 || len(pulled.Lines) != 2 {
		t.Fatalf("pulled %+v", pulled)
	}
	if bytes.Contains(w.pulledRaw(t, got.ID), []byte("Budi")) || bytes.Contains(w.pulledRaw(t, got.ID), []byte("0812")) {
		t.Fatal("buyer data reached the device")
	}

	// The owner: forward only. Shipping before processing is refused.
	owner := w.a.cashier
	if _, err := w.svc.Act(ctx, w.a.biz, owner, got.ID, api.OrderAction{Action: api.ActionShip}); err == nil {
		t.Fatal("shipped before processing")
	}
	if _, err := w.svc.Act(ctx, w.a.biz, owner, got.ID, api.OrderAction{Action: api.ActionProcess}); err != nil {
		t.Fatal(err)
	}

	// The cashier makes the bill (the id the server fixed) and links it.
	at := time.Now().UTC().Add(-time.Minute)
	_, bp := openBill(w.a, "takeaway", at)
	bp["order"].(map[string]any)["id"] = billID
	for _, l := range bp["lines"].([]map[string]any) {
		l["order_id"] = billID
	}
	want(t, w.mut(t, w.a.dev(), "order.save_open", bp, at), syncapi.Applied, "")
	wrong := map[string]any{"storefront_order_id": got.ID, "order_id": uuid.New()}
	if res := w.mut(t, w.a.dev(), api.MutationLink, wrong, at); res.Outcome != syncapi.Rejected || res.Code != api.RejectBillMismatch {
		t.Fatalf("link to another bill: %+v", res)
	}
	want(t, w.mut(t, w.a.dev(), api.MutationLink, map[string]any{"storefront_order_id": got.ID, "order_id": billID}, at), syncapi.Applied, "")
	want(t, w.mut(t, w.a.dev(), api.MutationLink, map[string]any{"storefront_order_id": got.ID, "order_id": billID}, at), syncapi.Applied, "") // again
	if p, ok := w.pulledStore(t)[got.ID]; ok && p != nil {
		t.Fatalf("a linked order is still pulled: %+v", p)
	}
	// A linked order cannot be cancelled here.
	_, err = w.svc.Act(ctx, w.a.biz, owner, got.ID, api.OrderAction{Action: api.ActionCancel})
	wantProblem(t, err, "order_linked")

	// Pickup: handed over at the shop.
	if d, err := w.svc.Act(ctx, w.a.biz, owner, got.ID, api.OrderAction{Action: api.ActionDeliver}); err != nil || d.Status != api.StatusDelivered {
		t.Fatalf("deliver %+v %v", d, err)
	}

	// A transfer order shipped by the mock courier: booked, notified, completed; the owner sees the buyer.
	cin := w.order(lines...)
	cin.PayMethod = api.PayTransfer
	cin.Quote.City, cin.Quote.Service = "Bandung", sfprovider.MockServiceFast
	cgot, err := w.svc.Place(ctx, "kopi-a", cin)
	if err != nil || cgot.ShippingFee != q.ShippingFee {
		t.Fatalf("place courier order %+v %v", cgot, err)
	}
	got = cgot
	for _, a := range []string{api.ActionConfirm, api.ActionProcess} {
		if _, err := w.svc.Act(ctx, w.a.biz, owner, got.ID, api.OrderAction{Action: a}); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
	}

	// Ship: booked at the mock courier; its notifications move the order.
	d, err := w.svc.Act(ctx, w.a.biz, owner, got.ID, api.OrderAction{Action: api.ActionShip})
	if err != nil || d.Status != api.StatusShipped || d.Shipment == nil || !strings.HasPrefix(d.Shipment.TrackingNo, "MOCK") || !d.Shipment.Sample {
		t.Fatalf("ship %+v %v", d, err)
	}
	d, err = w.svc.SimulateCourier(ctx, w.a.biz, got.ID, "in_transit")
	if err != nil || d.Shipment.Status != "in_transit" || d.Status != api.StatusShipped {
		t.Fatalf("in transit %+v %v", d, err)
	}
	d, err = w.svc.SimulateCourier(ctx, w.a.biz, got.ID, "delivered")
	if err != nil || d.Status != api.StatusDelivered || d.Shipment.Status != "delivered" {
		t.Fatalf("delivered %+v %v", d, err)
	}
	// A late "in transit" does not move the shipment back.
	if d, err = w.svc.SimulateCourier(ctx, w.a.biz, got.ID, "in_transit"); err != nil || d.Shipment.Status != "delivered" {
		t.Fatalf("late event %+v %v", d, err)
	}
	if d, err = w.svc.Act(ctx, w.a.biz, owner, got.ID, api.OrderAction{Action: api.ActionComplete}); err != nil || d.Status != api.StatusCompleted {
		t.Fatalf("complete %+v %v", d, err)
	}
	if d.Buyer == nil || d.Buyer.Recipient != "Budi Santoso" || d.Buyer.Phone != "081234567890" {
		t.Fatalf("the owner must see the buyer: %+v", d.Buyer)
	}
	// Status never moves back, whoever asks (the trigger holds even for the table owner), and nothing is deleted.
	_, err = w.svc.Act(ctx, w.a.biz, owner, got.ID, api.OrderAction{Action: api.ActionProcess})
	wantProblem(t, err, "invalid_transition")
	if err := w.execErr(w.a.biz, `update storefront_orders set status = 'confirmed' where id = $1`, got.ID); err == nil {
		t.Fatal("status moved back")
	}
	if err := w.execErr(w.a.biz, `update storefront_orders set total = 1, goods_total = 1, shipping_fee = 0 where id = $1`, got.ID); err == nil {
		t.Fatal("money changed")
	}
	if err := w.execErr(w.a.biz, `delete from storefront_orders where id = $1`, got.ID); err == nil {
		t.Fatal("an order was deleted")
	}
	if err := w.execErr(w.a.biz, `update storefront_order_lines set qty = 9 where order_id = $1`, got.ID); err == nil {
		t.Fatal("a line changed")
	}

	// Retention: 90 days after it ended the buyer's data is blanked; the order stays.
	if n, err := w.svc.Anonymize(ctx, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || n != 0 {
		t.Fatalf("anonymize too early: %d %v", n, err)
	}
	w.exec(t, w.a.biz, `update storefront_orders set status_at = now() - interval '100 days' where id = $1`, got.ID)
	if n, err := w.svc.Anonymize(ctx, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || n != 1 {
		t.Fatalf("anonymize: %d %v", n, err)
	}
	if d, err = w.svc.Order(ctx, w.a.biz, got.ID); err != nil || d.Buyer == nil || !d.Buyer.Anonymized || d.Buyer.Phone != "" || d.Buyer.Address != "" || d.Status != api.StatusCompleted {
		t.Fatalf("after retention %+v %v", d, err)
	}
}

func TestStorefrontRefusesWhatTheShopDoesNotSell(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	// Sold out, unlisted (shop b's variant), and no price field exists to forge.
	_, err := w.svc.Quote(ctx, "kopi-a", api.QuoteInput{Lines: []api.QuoteLine{{VariantID: w.soldOutV, Qty: 1}}})
	wantProblem(t, err, "sold_out")
	_, err = w.svc.Quote(ctx, "kopi-a", api.QuoteInput{Lines: []api.QuoteLine{{VariantID: w.b.coffee, Qty: 1}}})
	wantProblem(t, err, "unknown_item")
	_, err = w.svc.Place(ctx, "kopi-a", func() api.NewOrder {
		o := w.order(api.QuoteLine{VariantID: w.soldOutV, Qty: 1})
		return o
	}())
	wantProblem(t, err, "sold_out")
	// Cash on delivery and pickup need no courier and no provider; a city without a rate has no own courier.
	in := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 1})
	in.PayMethod, in.Quote.Fulfillment = api.PayCOD, api.FulfillPickup
	got, err := w.svc.Place(ctx, "kopi-a", in)
	if err != nil || got.ShippingFee != 0 || got.Payment.Status != api.PaymentUnpaid || got.CourierName != "" {
		t.Fatalf("cod pickup %+v %v", got, err)
	}
	if d, err := w.svc.Act(ctx, w.a.biz, w.a.cashier, got.ID, api.OrderAction{Action: api.ActionConfirm}); err != nil || d.Status != api.StatusConfirmed {
		t.Fatalf("confirm %+v %v", d, err)
	}
	if d, err := w.svc.Act(ctx, w.a.biz, w.a.cashier, got.ID, api.OrderAction{Action: api.ActionComplete}); err == nil {
		t.Fatalf("completed before it was processed or paid: %+v", d)
	}
	in2 := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 1})
	in2.Quote.Fulfillment, in2.Buyer.City = api.FulfillOwnCourier, "Surabaya"
	_, err = w.svc.Place(ctx, "kopi-a", in2)
	wantProblem(t, err, "no_shipping_rate")
	// A method the owner did not turn on is refused.
	if _, err := w.svc.PutSettings(ctx, w.a.biz, api.Settings{Slug: "kopi-a", OutletID: w.a.outlet, Enabled: true, Accepting: true, PayCOD: true, ShipPickup: true}); err != nil {
		t.Fatal(err)
	}
	in3 := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 1})
	_, err = w.svc.Place(ctx, "kopi-a", in3)
	wantProblem(t, err, "method_unavailable")
	// Transfer: the owner confirms the payment with a note, then it is paid and confirmed.
	if _, err := w.svc.PutSettings(ctx, w.a.biz, api.Settings{Slug: "kopi-a", OutletID: w.a.outlet, Enabled: true, Accepting: true, PayTransfer: true, TransferInfo: "BCA 123", ShipPickup: true}); err != nil {
		t.Fatal(err)
	}
	in4 := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 1})
	in4.PayMethod, in4.Quote.Fulfillment = api.PayTransfer, api.FulfillPickup
	tr, err := w.svc.Place(ctx, "kopi-a", in4)
	if err != nil || tr.Payment.TransferInfo != "BCA 123" {
		t.Fatalf("transfer %+v %v", tr, err)
	}
	if d, err := w.svc.Act(ctx, w.a.biz, w.a.cashier, tr.ID, api.OrderAction{Action: api.ActionConfirm, Note: "bukti transfer 12:30"}); err != nil || d.PaymentStatus != api.PaymentPaid || d.ProofNote != "bukti transfer 12:30" {
		t.Fatalf("transfer confirm %+v %v", d, err)
	}
	// Unlisting a product (tea and coffee share one product here) takes it off the shop.
	if err := w.svc.SetProduct(ctx, w.a.biz, w.teaP, api.CatalogPatch{Listed: false}); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.Quote(ctx, "kopi-a", api.QuoteInput{Lines: []api.QuoteLine{{VariantID: w.a.tea, Qty: 1}}})
	wantProblem(t, err, "unknown_item")
}

func TestStorefrontIsolationSwitchAndRoutes(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	// Shop b is its own shop: a slug of a shop that is not set up, or off, is not found.
	if _, err := w.svc.Shop(ctx, "toko-b"); err == nil {
		t.Fatal("an unknown slug was found")
	}
	if _, err := w.svc.PutSettings(ctx, w.b.biz, api.Settings{Slug: "kopi-a", OutletID: w.b.outlet}); err == nil {
		t.Fatal("two shops took one slug")
	}
	if _, err := w.svc.PutSettings(ctx, w.b.biz, api.Settings{Slug: "toko-b", OutletID: w.b.outlet, Enabled: true, Accepting: true, PayCOD: true, ShipPickup: true}); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.SetProduct(ctx, w.b.biz, w.productOf(t, w.b.biz, w.b.coffee), api.CatalogPatch{Listed: true}); err != nil {
		t.Fatal(err)
	}
	// Shop a's product cannot be taken to shop b (a variant of another business is unknown there), and shop a's product
	// id cannot be listed by shop b.
	_, err := w.svc.Quote(ctx, "toko-b", api.QuoteInput{Lines: []api.QuoteLine{{VariantID: w.a.coffee, Qty: 1}}})
	wantProblem(t, err, "unknown_item")
	if err := w.svc.SetProduct(ctx, w.b.biz, w.coffeeP, api.CatalogPatch{Listed: true}); err == nil {
		t.Fatal("shop b listed a product of shop a")
	}
	// A tracking token of shop a is nothing in b: it only resolves through its own hash.
	in := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 1})
	in.PayMethod, in.Quote.Fulfillment = api.PayCOD, api.FulfillPickup
	if _, err := w.svc.Place(ctx, "kopi-a", in); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Track(ctx, base64Token()); err == nil {
		t.Fatal("a guessed token tracked an order")
	}
	if tr, err := w.svc.Track(ctx, in.Token); err != nil || tr.Status != api.StatusAwaitingPayment {
		t.Fatalf("track %+v %v", tr, err)
	}
	if rows, _, err := w.svc.Orders(ctx, w.b.biz, "", "", 50); err != nil || len(rows) != 0 {
		t.Fatalf("shop b sees %d orders of shop a (%v)", len(rows), err)
	}

	// Module off: every public route is gone, the admin answers module_not_active, and nothing leaks.
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Shop(ctx, "kopi-a"); err == nil {
		t.Fatal("the shop answered with the module off")
	}
	if _, err := w.svc.Track(ctx, in.Token); err == nil {
		t.Fatal("tracking answered with the module off")
	}
	if _, err := w.svc.Overview(ctx, w.a.biz); err == nil {
		t.Fatal("the admin answered with the module off")
	}
	if _, err := w.svc.Place(ctx, "kopi-a", in); err == nil {
		t.Fatal("an order was taken with the module off")
	}
}

func TestStorefrontPublicHTTP(t *testing.T) {
	w := newStoreWorld(t)
	w.setup(t)
	var logs bytes.Buffer
	h := apihttp.New(apihttp.Deps{Log: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})), Storefront: w.svc})
	do := func(ip, method, path, ctype, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		req.RemoteAddr = ip + ":4444"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := do("203.0.113.7", "GET", "/v1/public/store/kopi-a", "", "")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("shop %d %v", rec.Code, rec.Header())
	}
	// Forged prices and totals are not read.
	body := `{"lines":[{"variant_id":"` + w.a.tea.String() + `","qty":2,"unit_price":1,"price":1}],"total":1,"fulfillment":"pickup"}`
	rec = do("203.0.113.7", "POST", "/v1/public/store/kopi-a/quote", "application/json", body)
	var q api.Quote
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &q) != nil || q.Subtotal != 40000 {
		t.Fatalf("quote %d %s", rec.Code, rec.Body)
	}
	// A form post is refused; a real order works and leaves no personal data in the logs.
	order := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 1})
	payload := `{"id":"` + order.ID.String() + `","token":"` + order.Token + `","lines":[{"variant_id":"` + w.a.coffee.String() + `","qty":1}],` +
		`"fulfillment":"courier","service":"` + sfprovider.MockServiceRegular + `","pay_method":"cod","recipient":"Budi Santoso","phone":"081234567890","address":"Jl. Mawar 12 RT 3","city":"Bandung"}`
	if rec = do("203.0.113.8", "POST", "/v1/public/store/kopi-a/orders", "application/x-www-form-urlencoded", payload); rec.Code != 400 {
		t.Fatalf("form post %d", rec.Code)
	}
	rec = do("203.0.113.8", "POST", "/v1/public/store/kopi-a/orders", "application/json", payload)
	if rec.Code != 201 {
		t.Fatalf("order %d %s", rec.Code, rec.Body)
	}
	for _, pii := range []string{"Budi", "081234567890", "Mawar", order.Token} {
		if strings.Contains(rec.Body.String(), pii) || strings.Contains(logs.String(), pii) {
			t.Fatalf("%q leaked in a response or the logs", pii)
		}
	}
	if rec = do("203.0.113.9", "GET", "/v1/public/store-orders/"+order.Token, "", ""); rec.Code != 200 {
		t.Fatalf("track %d", rec.Code)
	}
	if strings.Contains(logs.String(), order.Token) {
		t.Fatal("the tracking token is in the logs")
	}
	// A flood from one address to one shop is slowed down (3 orders per 10 minutes).
	limited := false
	for i := 0; i < 6 && !limited; i++ {
		limited = do("198.51.100.5", "POST", "/v1/public/store/kopi-a/orders", "application/json", `{}`).Code == 429
	}
	if !limited {
		t.Fatal("orders were not rate limited")
	}
	if rec = do("203.0.113.7", "GET", "/v1/public/store/nope-nope", "", ""); rec.Code != 404 {
		t.Fatalf("unknown shop %d", rec.Code)
	}
	// The courier webhook: unsigned is refused.
	if rec = do("203.0.113.7", "POST", "/v1/webhooks/shipping/mock", "application/json", `{"event_id":"x"}`); rec.Code != 401 {
		t.Fatalf("unsigned webhook %d", rec.Code)
	}
}

func TestStorefrontLinksCountClicksOnly(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	if _, err := w.svc.AddLink(ctx, w.a.biz, api.LinkInput{Kind: "social", Label: "Instagram", URL: "javascript:alert(1)", Enabled: true}); err == nil {
		t.Fatal("a javascript link was accepted")
	}
	l, err := w.svc.AddLink(ctx, w.a.biz, api.LinkInput{Kind: "social", Label: "Instagram", URL: "https://instagram.com/kopi-a", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	page, err := w.svc.Links(ctx, "kopi-a")
	if err != nil || len(page.Links) != 1 || !page.Shop {
		t.Fatalf("page %+v %v", page, err)
	}
	for i := 0; i < 3; i++ {
		if err := w.svc.ClickLink(ctx, "kopi-a", l.ID); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := w.svc.AdminLinks(ctx, w.a.biz)
	if err != nil || len(rows) != 1 || rows[0].Clicks != 3 {
		t.Fatalf("links %+v %v", rows, err)
	}
	if err := w.svc.ClickLink(ctx, "kopi-a", uuid.New()); err == nil {
		t.Fatal("a click on an unknown link counted")
	}
}

// pulledStore reads the entity storefront_order as device K1 of shop a pulls it (latest state; nil = archived).
type pulledOrder struct {
	BillID      uuid.UUID      `json:"bill_id"`
	GoodsTotal  int64          `json:"goods_total"`
	ShippingFee int64          `json:"shipping_fee"`
	Total       int64          `json:"total"`
	Pricing     map[string]any `json:"pricing"`
	Lines       []struct {
		Qty int `json:"qty"`
	} `json:"lines"`
}

func (w *storeWorld) pulledStore(t *testing.T) map[uuid.UUID]*pulledOrder {
	t.Helper()
	out := map[uuid.UUID]*pulledOrder{}
	for id, raw := range w.pullStoreRaw(t) {
		if raw == nil {
			out[id] = nil
			continue
		}
		var o pulledOrder
		if err := json.Unmarshal(raw, &o); err != nil {
			t.Fatal(err)
		}
		out[id] = &o
	}
	return out
}

func (w *storeWorld) pulledRaw(t *testing.T, id uuid.UUID) []byte { return w.pullStoreRaw(t)[id] }

func (w *storeWorld) pullStoreRaw(t *testing.T) map[uuid.UUID]json.RawMessage {
	t.Helper()
	out := map[uuid.UUID]json.RawMessage{}
	cursor := int64(0)
	for {
		page, err := w.salesWorld.svc.Pull(context.Background(), w.a.dev(), cursor, 500)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Changes {
			if c.Entity != api.EntityOrder {
				continue
			}
			if c.Op == "archive" || len(c.Data) == 0 {
				out[c.EntityID] = nil
				continue
			}
			out[c.EntityID] = c.Data
		}
		if page.Cursor == cursor || len(page.Changes) == 0 {
			return out
		}
		cursor = page.Cursor
	}
}

// PAR-18/PAR-11 review: a buyer who paid by QRIS and closed the page still reaches the till, with no one polling. The mock's
// signed notification (the webhook path) captures the intent; the event moves the order on.
func TestStorefrontQRISPaidReachesTheTillWithoutPolling(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	lines := []api.QuoteLine{{VariantID: w.a.coffee, Qty: 2}}
	in := w.order(lines...)
	in.Quote.Fulfillment = api.FulfillPickup
	got, err := w.svc.Place(ctx, "kopi-a", in)
	if err != nil || got.Payment.Status != api.PaymentAwaiting {
		t.Fatalf("place %+v %v", got, err)
	}
	var intentID uuid.UUID
	w.scan(t, w.a.biz, `select intent_id from storefront_orders where id = $1`, &intentID, got.ID)
	// The charge is for the full order total.
	var amount int64
	w.scan(t, w.a.biz, `select amount from payment_intents where id = $1`, &amount, intentID)
	if amount != got.Total {
		t.Fatalf("intent amount %d, order total %d", amount, got.Total)
	}

	// Paid on the buyer's phone through the signed webhook; nobody calls Track, Order or the admin list.
	if _, err := w.intents.Simulate(ctx, w.a.biz, intentID, "paid", nil); err != nil {
		t.Fatal(err)
	}
	if w.pulledStore(t)[got.ID] != nil {
		t.Fatal("pulled before the event was delivered")
	}
	settle(t, w.found, w.d.Owner, w.a.biz)
	if n := w.count(t, w.a.biz, `select count(*) from storefront_orders where id = $1 and payment_status = 'paid' and status = 'confirmed'`, got.ID); n != 1 {
		t.Fatal("the paid order was not confirmed by the event")
	}
	if w.pulledStore(t)[got.ID] == nil {
		t.Fatal("the paid order did not reach the till")
	}
	// A paid QRIS order is not cancelled here: there is no refund path.
	d, err := w.svc.Order(ctx, w.a.biz, got.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range d.Actions {
		if a == api.ActionCancel {
			t.Fatal("cancel is offered for a paid QRIS order")
		}
	}
	_, err = w.svc.Act(ctx, w.a.biz, w.a.cashier, got.ID, api.OrderAction{Action: api.ActionCancel})
	wantProblem(t, err, "qris_paid_no_cancel")
}

// An intent that expires (no payment) closes the order through the event as well.
func TestStorefrontQRISClosedIntentCancelsTheOrderWithoutPolling(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	in := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 1})
	in.Quote.Fulfillment = api.FulfillPickup
	got, err := w.svc.Place(ctx, "kopi-a", in)
	if err != nil {
		t.Fatal(err)
	}
	var intentID uuid.UUID
	w.scan(t, w.a.biz, `select intent_id from storefront_orders where id = $1`, &intentID, got.ID)
	if _, err := w.intents.Simulate(ctx, w.a.biz, intentID, "expired", nil); err != nil {
		t.Fatal(err)
	}
	settle(t, w.found, w.d.Owner, w.a.biz)
	if n := w.count(t, w.a.biz, `select count(*) from storefront_orders where id = $1 and status = 'cancelled'`, got.ID); n != 1 {
		t.Fatal("the order was not ended by the closed intent")
	}
}

// A tracking token another order uses is a conflict (409), not a server error.
func TestStorefrontDuplicateTokenIsAConflict(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	a := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 1})
	a.PayMethod, a.Quote.Fulfillment = api.PayCOD, api.FulfillPickup
	if _, err := w.svc.Place(ctx, "kopi-a", a); err != nil {
		t.Fatal(err)
	}
	b := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 1})
	b.PayMethod, b.Quote.Fulfillment, b.Token = api.PayCOD, api.FulfillPickup, a.Token
	_, err := w.svc.Place(ctx, "kopi-a", b)
	wantProblem(t, err, "token_taken")
}

// A courier order paid by QRIS: the charge is the full total (goods plus shipping), the till pulls the shipping fee, and a bill
// carrying it as a fixed, non-taxable fee totals exactly what the buyer paid, so the intent claim matches.
func TestStorefrontCourierOrderPaidByQRISReachesTheTillWithMatchingTotal(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	in := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 2}, api.QuoteLine{VariantID: w.a.tea, Qty: 1})
	in.Quote.City, in.Quote.Service = "Bandung", sfprovider.MockServiceFast
	got, err := w.svc.Place(ctx, "kopi-a", in)
	if err != nil || got.ShippingFee <= 0 || got.GoodsTotal != 55500 || got.Total != got.GoodsTotal+got.ShippingFee || got.Payment.Status != api.PaymentAwaiting {
		t.Fatalf("place %+v %v", got, err)
	}
	var intentID uuid.UUID
	var amount int64
	w.scan(t, w.a.biz, `select intent_id from storefront_orders where id = $1`, &intentID, got.ID)
	w.scan(t, w.a.biz, `select amount from payment_intents where id = $1`, &amount, intentID)
	if amount != got.Total {
		t.Fatalf("intent amount %d, order total %d", amount, got.Total)
	}
	if _, err := w.svc.SimulatePay(ctx, in.Token); err != nil {
		t.Fatal(err)
	}
	pulled := w.pulledStore(t)[got.ID]
	if pulled == nil || pulled.ShippingFee != got.ShippingFee || pulled.Total != got.Total || pulled.GoodsTotal != 55500 {
		t.Fatalf("pulled %+v", pulled)
	}

	// The bill the till saves: the goods plus the shipping fee as a fixed, non-taxable, order-level fee.
	at := time.Now().UTC().Add(-time.Minute)
	_, bp := openBill(w.a, "takeaway", at)
	o := bp["order"].(map[string]any)
	o["id"] = pulled.BillID
	o["fees"] = []map[string]any{{"name": "Ongkir", "kind": "amount", "value": pulled.ShippingFee}}
	for _, l := range bp["lines"].([]map[string]any) {
		l["order_id"] = pulled.BillID
	}
	want(t, w.mut(t, w.a.dev(), "order.save_open", bp, at), syncapi.Applied, "")
	bill := w.pullOpen(t, w.a.dev())[pulled.BillID]
	if bill == nil || bill.Total != pulled.Total {
		t.Fatalf("bill %+v, order total %d", bill, pulled.Total)
	}
}

// PAR-18 finishing: the order keeps a copy of the rates it was priced with, and the shipping fee is added after rounding, so a
// till bill made from it totals exactly the order even with rounding on and a shipping fee that is not a multiple of the unit.
func TestStorefrontRoundingOnAndOddShippingBillMatchesOrderTotal(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	w.exec(t, w.a.biz, `update business_settings set rounding_mode = 'up', rounding_unit = 1000 where business_id = $1`, w.a.biz)
	if _, err := w.svc.AddRate(ctx, w.a.biz, "Cimahi", 12345, nil); err != nil {
		t.Fatal(err)
	}
	in := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: 2}, api.QuoteLine{VariantID: w.a.tea, Qty: 1})
	in.Quote.Fulfillment, in.Quote.City = api.FulfillOwnCourier, "Cimahi"
	in.Buyer.City = "Cimahi"
	got, err := w.svc.Place(ctx, "kopi-a", in)
	// 50.000 + 11% = 55.500, rounded up to 56.000; the shipping fee of 12.345 is paid as it is.
	if err != nil || got.GoodsTotal != 56000 || got.ShippingFee != 12345 || got.Total != 68345 {
		t.Fatalf("place %+v %v", got, err)
	}
	if _, err := w.svc.SimulatePay(ctx, in.Token); err != nil {
		t.Fatal(err)
	}
	// The owner changes the rates afterwards: the copy kept with the order does not follow.
	w.exec(t, w.a.biz, `update business_settings set rounding_mode = 'none', tax_rate_bp = 0 where business_id = $1`, w.a.biz)
	pulled := w.pulledStore(t)[got.ID]
	if pulled == nil || pulled.Total != 68345 || pulled.Pricing["rounding_mode"] != "up" || pulled.Pricing["rounding_unit"] != float64(1000) || pulled.Pricing["tax_rate_bp"] != float64(1100) {
		t.Fatalf("pulled %+v", pulled)
	}
	// The bill the till saves: the copy of the rates, and the shipping fee as a fee after rounding.
	at := time.Now().UTC().Add(-time.Minute)
	_, bp := openBill(w.a, "takeaway", at)
	o := bp["order"].(map[string]any)
	o["id"], o["service_charge_bp"], o["service_order_types"] = pulled.BillID, 0, []string{}
	o["tax_rate_bp"], o["rounding_mode"], o["rounding_unit"] = 1100, "up", 1000
	o["fees"] = []map[string]any{{"name": "Ongkir", "kind": "amount", "value": pulled.ShippingFee, "after_rounding": true}}
	for _, l := range bp["lines"].([]map[string]any) {
		l["order_id"] = pulled.BillID
	}
	want(t, w.mut(t, w.a.dev(), "order.save_open", bp, at), syncapi.Applied, "")
	bill := w.pullOpen(t, w.a.dev())[pulled.BillID]
	if bill == nil || bill.Total != 68345 {
		t.Fatalf("bill %+v, want total 68345", bill)
	}
}

// stockOf turns on stock tracking for the coffee with n on hand at the shop's outlet.
func (w *storeWorld) stockOf(t *testing.T, n int) {
	t.Helper()
	w.exec(t, w.a.biz, `update products set track_stock = true where business_id = $1 and id = $2`, w.a.biz, w.coffeeP)
	w.exec(t, w.a.biz, `insert into stock_balances (business_id, outlet_id, variant_id, on_hand) values ($1, $2, $3, $4)
		on conflict (business_id, outlet_id, variant_id) do update set on_hand = excluded.on_hand`, w.a.biz, w.a.outlet, w.a.coffee, n)
}

func (w *storeWorld) pickup(method string, qty int) api.NewOrder {
	in := w.order(api.QuoteLine{VariantID: w.a.coffee, Qty: qty})
	in.PayMethod, in.Quote.Fulfillment = method, api.FulfillPickup
	return in
}

// Two buyers race for the last unit: exactly one order is made, the other is told it is sold out. Cancelling gives the stock back.
func TestStorefrontStockHeldBetweenPlacementAndCancel(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	w.stockOf(t, 1)
	a, b := w.pickup(api.PayCOD, 1), w.pickup(api.PayCOD, 1)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, in := range []api.NewOrder{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.svc.Place(ctx, "kopi-a", in)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	ok, soldOut := 0, 0
	for err := range errs {
		var pe *apperr.Error
		switch {
		case err == nil:
			ok++
		case asProblem(err, &pe) && pe.Code() == "sold_out":
			soldOut++
		default:
			t.Fatalf("unexpected error %v", err)
		}
	}
	if ok != 1 || soldOut != 1 {
		t.Fatalf("ok %d, sold out %d: the last unit was sold twice or not at all", ok, soldOut)
	}
	if n := w.count(t, w.a.biz, `select count(*) from storefront_orders`); n != 1 {
		t.Fatalf("%d orders stored, want 1 (the refused one rolled back)", n)
	}
	// The held unit shows as sold out on the page and in a quote.
	shop, err := w.svc.Shop(ctx, "kopi-a")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range shop.Products {
		for _, v := range p.Variants {
			if v.ID == w.a.coffee && v.InStock {
				t.Fatal("the held unit is still offered")
			}
		}
	}
	_, err = w.svc.Quote(ctx, "kopi-a", api.QuoteInput{Lines: []api.QuoteLine{{VariantID: w.a.coffee, Qty: 1}}})
	wantProblem(t, err, "sold_out")
	// The owner cancels the one that won: the unit is free again.
	var held uuid.UUID
	w.scan(t, w.a.biz, `select order_id from storefront_stock_holds where released_at is null`, &held)
	if _, err := w.svc.Act(ctx, w.a.biz, w.a.cashier, held, api.OrderAction{Action: api.ActionCancel}); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from storefront_stock_holds where released_at is null`); n != 0 {
		t.Fatalf("%d holds left after the cancel", n)
	}
	if _, err := w.svc.Place(ctx, "kopi-a", w.pickup(api.PayCOD, 1)); err != nil {
		t.Fatalf("the freed unit could not be ordered: %v", err)
	}
	// A hold never changes its quantity and is never deleted.
	if err := w.execErr(w.a.biz, `delete from storefront_stock_holds`); err == nil {
		t.Fatal("a hold was deleted")
	}
	if err := w.execErr(w.a.biz, `update storefront_stock_holds set qty = 5`); err == nil {
		t.Fatal("a hold changed its quantity")
	}
}

// An order nobody confirms gives its stock back when its window passes; a closed QRIS intent releases at once; confirming
// stops the clock.
func TestStorefrontStockHoldExpiresAndReleases(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	w.stockOf(t, 2)
	idle, err := w.svc.Place(ctx, "kopi-a", w.pickup(api.PayCOD, 1))
	if err != nil {
		t.Fatal(err)
	}
	sure := w.pickup(api.PayCOD, 1)
	kept, err := w.svc.Place(ctx, "kopi-a", sure)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Act(ctx, w.a.biz, w.a.cashier, kept.ID, api.OrderAction{Action: api.ActionConfirm}); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.Place(ctx, "kopi-a", w.pickup(api.PayCOD, 1))
	wantProblem(t, err, "sold_out")
	// A QRIS order that closes (the buyer never paid) releases without anyone polling.
	w.clock.add(api.HoldWindow + time.Minute)
	got, err := w.svc.Place(ctx, "kopi-a", w.pickup(api.PayQRIS, 1))
	if err != nil {
		t.Fatalf("the lapsed hold still counted: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from storefront_orders where id = $1 and status = 'cancelled'`, idle.ID); n != 1 {
		t.Fatal("the unconfirmed order was not ended when its hold lapsed")
	}
	if n := w.count(t, w.a.biz, `select count(*) from storefront_orders where id = $1 and status = 'confirmed'`, kept.ID); n != 1 {
		t.Fatal("the confirmed order lost its hold")
	}
	_, err = w.svc.Place(ctx, "kopi-a", w.pickup(api.PayCOD, 1))
	wantProblem(t, err, "sold_out")
	var intentID uuid.UUID
	w.scan(t, w.a.biz, `select intent_id from storefront_orders where id = $1`, &intentID, got.ID)
	if _, err := w.intents.Simulate(ctx, w.a.biz, intentID, "expired", nil); err != nil {
		t.Fatal(err)
	}
	settle(t, w.found, w.d.Owner, w.a.biz)
	if _, err := w.svc.Place(ctx, "kopi-a", w.pickup(api.PayCOD, 1)); err != nil {
		t.Fatalf("the closed QRIS intent did not release its stock: %v", err)
	}
}

// Product photos: a listed product's thumbnail is served through the shop slug, nothing else of the business is.
func TestStorefrontProductPhotoThroughTheShop(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	st, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := platformcore.NewFiles(tenant.New(w.d.App), st, filesMaxBytes)
	w.svc.SetFiles(files)
	f, err := files.Upload(ctx, w.a.biz, platformapi.UploadFile{ID: uuid.New(), Kind: platformapi.FileProductImage, Data: photoJPEG(t, 400, 300)}, platformapi.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	w.exec(t, w.a.biz, `update products set image_file_id = $2 where business_id = $1 and id = $3`, w.a.biz, f.ID, w.coffeeP)
	shop, err := w.svc.Shop(ctx, "kopi-a")
	if err != nil {
		t.Fatal(err)
	}
	withPhoto := 0
	for _, p := range shop.Products {
		if p.PhotoURL != "" {
			withPhoto++
			if p.ID != w.coffeeP || p.PhotoURL != "/v1/public/store/kopi-a/photo/"+w.coffeeP.String() {
				t.Fatalf("photo url %q of %s", p.PhotoURL, p.Name)
			}
		}
	}
	if withPhoto != 1 {
		t.Fatalf("%d products with a photo, want 1", withPhoto)
	}
	c, err := w.svc.Photo(ctx, "kopi-a", w.coffeeP)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(c.Body)
	c.Body.Close()
	if len(body) == 0 || !strings.HasPrefix(c.ContentType, "image/") {
		t.Fatalf("photo %q, %d bytes", c.ContentType, len(body))
	}
	// A product that is not listed (a product of shop b), another shop's slug, and an unknown shop.
	if _, err := w.svc.Photo(ctx, "kopi-a", w.productOf(t, w.b.biz, w.b.coffee)); err == nil {
		t.Fatal("a photo of another business was served")
	}
	if _, err := w.svc.Photo(ctx, "tidak-ada", w.coffeeP); err == nil {
		t.Fatal("a photo of an unknown shop was served")
	}
	if _, err := w.svc.Photo(ctx, "kopi-a", w.soldOutP); err == nil {
		t.Fatal("a product without a photo answered")
	}
}

// G2: the map point is both or neither, inside the globe, and reaches the public page.
func TestStorefrontMapPoint(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	in := api.Settings{Slug: "kopi-a", OutletID: w.a.outlet, Enabled: true, Accepting: true, ShipPickup: true}
	lat, lng, bad := -6.9175, 107.6191, 91.0
	in.Latitude = &lat
	_, err := w.svc.PutSettings(ctx, w.a.biz, in)
	wantProblem(t, err, "invalid_map_point")
	in.Longitude = &lng
	in.Latitude = &bad
	_, err = w.svc.PutSettings(ctx, w.a.biz, in)
	wantProblem(t, err, "invalid_map_point")
	in.Latitude = &lat
	if _, err := w.svc.PutSettings(ctx, w.a.biz, in); err != nil {
		t.Fatal(err)
	}
	w.exec(t, w.a.biz, `update outlets set address = 'Jl. Asia Afrika 8, Bandung' where business_id = $1 and id = $2`, w.a.biz, w.a.outlet)
	shop, err := w.svc.Shop(ctx, "kopi-a")
	if err != nil || shop.Latitude == nil || *shop.Latitude != lat || shop.Longitude == nil || *shop.Longitude != lng || shop.Address != "Jl. Asia Afrika 8, Bandung" {
		t.Fatalf("shop %+v %v", shop, err)
	}
	in.Latitude, in.Longitude = nil, nil
	if _, err := w.svc.PutSettings(ctx, w.a.biz, in); err != nil {
		t.Fatal(err)
	}
	if shop, _ := w.svc.Shop(ctx, "kopi-a"); shop.Latitude != nil || shop.Longitude != nil {
		t.Fatal("the point was not cleared")
	}
}

// The cashier closes the bill of an online order: until the stock movement of the sale exists (the core takes stock from the
// order.paid event, later) the hold still counts, so nobody else can order the same unit in that window; afterwards the
// stock itself is lower and the unit is taken exactly once.
func TestStorefrontHoldCountsUntilTheTillBillTookTheStock(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	w.stockOf(t, 2)
	in := w.pickup(api.PayCOD, 2)
	got, err := w.svc.Place(ctx, "kopi-a", in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Act(ctx, w.a.biz, w.a.cashier, got.ID, api.OrderAction{Action: api.ActionConfirm}); err != nil {
		t.Fatal(err)
	}
	var billID uuid.UUID
	w.scan(t, w.a.biz, `select bill_id from storefront_orders where id = $1`, &billID, got.ID)
	one := api.QuoteInput{Lines: []api.QuoteLine{{VariantID: w.a.coffee, Qty: 1}}}
	_, err = w.svc.Quote(ctx, "kopi-a", one)
	wantProblem(t, err, "sold_out")

	// The till saves the bill the server fixed and pays it (2 coffee and 1 tea; the tea is not counted).
	at := time.Now().UTC().Add(-time.Minute)
	_, bp := openBill(w.a, "takeaway", at)
	bp["order"].(map[string]any)["id"] = billID
	for _, l := range bp["lines"].([]map[string]any) {
		l["order_id"] = billID
	}
	want(t, w.mut(t, w.a.dev(), "order.save_open", bp, at), syncapi.Applied, "")
	number := bp["order"].(map[string]any)["number"].(string)
	pay := completeOf(w.a, billID, number, "takeaway", 0, bp["lines"].([]map[string]any), w.a.shift, at.Add(time.Minute))
	want(t, w.mut(t, w.a.dev(), "order.complete", pay, at.Add(time.Minute)), syncapi.Applied, "")
	if n := w.count(t, w.a.biz, `select count(*) from orders where id = $1 and status = 'paid'`, billID); n != 1 {
		t.Fatal("the bill is not closed")
	}
	// The event has not been delivered: no stock movement yet. The bill is closed, the hold must still count.
	if n := w.count(t, w.a.biz, `select count(*) from stock_movements where ref_id = $1`, billID); n != 0 {
		t.Fatalf("%d movements before the dispatcher ran", n)
	}
	_, err = w.svc.Quote(ctx, "kopi-a", one)
	wantProblem(t, err, "sold_out")
	if _, err := w.svc.Place(ctx, "kopi-a", w.pickup(api.PayCOD, 1)); err == nil {
		t.Fatal("the unit was sold again in the window between the closed bill and the stock deduction")
	}

	// The core takes the stock; the hold no longer counts (the stock itself is lower).
	settle(t, w.found, w.d.Owner, w.a.biz)
	if n := w.count(t, w.a.biz, `select count(*) from stock_movements where ref_id = $1 and variant_id = $2 and reason = 'sale'`, billID, w.a.coffee); n != 1 {
		t.Fatalf("%d sale movements for the coffee, want 1", n)
	}
	if n := w.count(t, w.a.biz, `select count(*) from stock_balances where variant_id = $1 and outlet_id = $2 and on_hand = 0`, w.a.coffee, w.a.outlet); n != 1 {
		t.Fatal("the stock was not taken once")
	}
	_, err = w.svc.Quote(ctx, "kopi-a", one)
	wantProblem(t, err, "sold_out") // nothing left, counted once (0 on hand, no double deduction from the hold)
	w.exec(t, w.a.biz, `update stock_balances set on_hand = 1 where variant_id = $1 and outlet_id = $2`, w.a.coffee, w.a.outlet)
	if _, err := w.svc.Quote(ctx, "kopi-a", one); err != nil {
		t.Fatalf("the settled hold still counts: %v", err)
	}
}

// The scheduled job settles lapsed holds without anyone opening the page or ordering.
func TestStorefrontExpireJobReleasesLapsedHolds(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	w.stockOf(t, 1)
	idle, err := w.svc.Place(ctx, "kopi-a", w.pickup(api.PayCOD, 1))
	if err != nil {
		t.Fatal(err)
	}
	w.clock.add(api.HoldWindow + time.Minute)
	if err := w.svc.ExpireAll(ctx); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from storefront_orders where id = $1 and status = 'cancelled'`, idle.ID); n != 1 {
		t.Fatal("the job did not cancel the lapsed order")
	}
	if n := w.count(t, w.a.biz, `select count(*) from storefront_stock_holds where order_id = $1 and released_at is not null`, idle.ID); n != 1 {
		t.Fatal("the job did not release the hold")
	}
	if storefront.ExpireJob == "" || storefront.ExpireEvery <= 0 {
		t.Fatal("job is not named")
	}
}

// A bundle in the shop reserves its components (the contents it has now): two buyers cannot both take a bundle whose
// components have one set left.
func TestStorefrontBundleReservesItsComponents(t *testing.T) {
	w := newStoreWorld(t)
	ctx := context.Background()
	w.setup(t)
	w.stockOf(t, 3) // coffee 3
	w.exec(t, w.a.biz, `insert into stock_balances (business_id, outlet_id, variant_id, on_hand) values ($1, $2, $3, 5)
		on conflict (business_id, outlet_id, variant_id) do update set on_hand = 5`, w.a.biz, w.a.outlet, w.a.tea)
	bundleP, bundleV := uuid.New(), uuid.New()
	w.exec(t, w.a.biz, `insert into products (id, business_id, name, track_stock) values ($1, $2, 'Paket Hemat', false)`, bundleP, w.a.biz)
	w.exec(t, w.a.biz, `insert into product_variants (id, business_id, product_id, is_default, sku, price) values ($1, $2, $3, true, 'PKT-1', 40000)`, bundleV, w.a.biz, bundleP)
	if _, err := bundles.NewService(tenant.New(w.d.App), w.found.Modules).Put(ctx, w.a.biz, bundleP, []bundlesapi.ComponentInput{
		{VariantID: w.a.coffee, Qty: 2}, {VariantID: w.a.tea, Qty: 1}}, bundlesapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.SetProduct(ctx, w.a.biz, bundleP, api.CatalogPatch{Listed: true, WeightG: 500}); err != nil {
		t.Fatal(err)
	}
	in := w.pickup(api.PayCOD, 1)
	in.Quote.Lines = []api.QuoteLine{{VariantID: bundleV, Qty: 1}}
	if _, err := w.svc.Place(ctx, "kopi-a", in); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from storefront_stock_holds where released_at is null and variant_id in ($1, $2)`, w.a.coffee, w.a.tea); n != 2 {
		t.Fatalf("%d component holds, want 2", n)
	}
	if n := w.count(t, w.a.biz, `select coalesce(sum(qty), 0) from storefront_stock_holds where released_at is null and variant_id = $1`, w.a.coffee); n != 2 {
		t.Fatalf("coffee held %d, want 2 (2 per bundle)", n)
	}
	// One coffee is left: a second bundle (2 coffee) is sold out; a single coffee still can be ordered.
	in2 := w.pickup(api.PayCOD, 1)
	in2.Quote.Lines = []api.QuoteLine{{VariantID: bundleV, Qty: 1}}
	_, err := w.svc.Place(ctx, "kopi-a", in2)
	wantProblem(t, err, "sold_out")
	if _, err := w.svc.Place(ctx, "kopi-a", w.pickup(api.PayCOD, 1)); err != nil {
		t.Fatalf("a single coffee should still be orderable: %v", err)
	}
}
