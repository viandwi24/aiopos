//go:build integration

package main

// MOD-06 (docs/specs/modules/sales-online-orders.md): channels and prices, the mutations online.orders.tag and
// online.orders.decide, the report with the owner's commission, the signed webhook of the mock provider, and
// isolation between businesses as pos_app. Real Postgres, through core/sync and the handlers main.go registers.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/onlineorders"
	"pos/api/internal/modules/onlineorders/api"
	"pos/api/internal/modules/onlineorders/provider"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

var onlineSecret = []byte("test-secret-not-real")

type onlineWorld struct {
	*salesWorld
	svc   *onlineorders.Service
	found *foundation
	mock  provider.Mock
	gofd  uuid.UUID // a channel of business a connected to the mock store "toko-a"
	grab  uuid.UUID // a channel of business a without a provider
	chB   uuid.UUID // a channel of business b connected to "toko-b"
}

func newOnlineWorld(t *testing.T) *onlineWorld {
	t.Helper()
	w := newSalesWorld(t)
	registerSyncEntities(w.svc)
	found, err := newFoundation(tenant.New(w.d.App), nil)
	if err != nil {
		t.Fatal(err)
	}
	registerOnlineSync(w.svc, found.Modules)
	mock := provider.Mock{Secret: onlineSecret}
	ow := &onlineWorld{salesWorld: w, found: found, mock: mock,
		svc: onlineorders.NewService(tenant.New(w.d.App), found.Modules, platform.Business{}, onlineorders.Options{Provider: mock, Now: time.Now})}
	ctx := context.Background()
	ow.gofd, ow.grab, ow.chB = uuid.New(), uuid.New(), uuid.New()
	bp := 1750
	if _, err := ow.svc.CreateChannel(ctx, w.a.biz, api.ChannelInput{ID: ow.gofd, Name: "GoFood", CommissionBP: bp}); err != nil {
		t.Fatal(err)
	}
	if _, err := ow.svc.CreateChannel(ctx, w.a.biz, api.ChannelInput{ID: ow.grab, Name: "GrabFood", CommissionBP: 2000}); err != nil {
		t.Fatal(err)
	}
	if _, err := ow.svc.CreateChannel(ctx, w.b.biz, api.ChannelInput{ID: ow.chB, Name: "GoFood"}); err != nil {
		t.Fatal(err)
	}
	code, ref := provider.MockCode, "toko-a"
	if _, err := ow.svc.UpdateChannel(ctx, w.a.biz, ow.gofd, api.ChannelPatch{ProviderCode: &code, ProviderStoreRef: &ref, SetProvider: true,
		InboundOutletID: &w.a.outlet, SetInboundOutlet: true}); err != nil {
		t.Fatal(err)
	}
	refB := "toko-b"
	if _, err := ow.svc.UpdateChannel(ctx, w.b.biz, ow.chB, api.ChannelPatch{ProviderCode: &code, ProviderStoreRef: &refB, SetProvider: true,
		InboundOutletID: &w.b.outlet, SetInboundOutlet: true}); err != nil {
		t.Fatal(err)
	}
	return ow
}

func (w *onlineWorld) tag(t *testing.T, order, channel uuid.UUID, ref *string) syncapi.Result {
	t.Helper()
	return w.mut(t, w.a.dev(), api.MutationTag, map[string]any{"order_id": order, "channel_id": channel, "external_ref": ref}, time.Now().UTC())
}

func (w *onlineWorld) decide(t *testing.T, inbound uuid.UUID, decision string, order *uuid.UUID) syncapi.Result {
	t.Helper()
	return w.mut(t, w.a.dev(), api.MutationDecide, map[string]any{"inbound_id": inbound, "decision": decision, "order_id": order}, time.Now().UTC())
}

func (w *onlineWorld) paid(t *testing.T) uuid.UUID {
	t.Helper()
	s := w.a.sale()
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	return s.id()
}

func (w *onlineWorld) hook(t *testing.T, store string, event string, lines []provider.Line) (http.Header, []byte) {
	t.Helper()
	ch := map[string]uuid.UUID{"toko-a": w.gofd, "toko-b": w.chB}[store]
	body, err := json.Marshal(provider.MockNotification{EventID: event, StoreRef: store, ConnectCode: w.mock.ConnectCode(ch, store), ExternalRef: "GF-" + event, Lines: lines, OccurredAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, w.mock.Sign(body, time.Now()))
	return h, body
}

func code(err error) string {
	if e, ok := err.(*apperr.Error); ok {
		return e.Code()
	}
	return "other"
}

func (w *onlineWorld) pendingIDs(t *testing.T, biz uuid.UUID) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	if err := tenant.New(w.d.App).ReadTx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select id from online_inbound_orders where status = 'pending' order by received_at`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOnlineChannelsAndPrices(t *testing.T) {
	w := newOnlineWorld(t)
	ctx := context.Background()

	// A name is unique among active channels of the business, without case; the other business may reuse it.
	if _, err := w.svc.CreateChannel(ctx, w.a.biz, api.ChannelInput{ID: uuid.New(), Name: "gofood"}); code(err) != "channel_name_taken" {
		t.Fatalf("duplicate name: %v", err)
	}
	// The same id sent again is the same channel, not a second one.
	if _, err := w.svc.CreateChannel(ctx, w.a.biz, api.ChannelInput{ID: w.grab, Name: "GrabFood", CommissionBP: 2000}); err != nil {
		t.Fatalf("resend: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from online_channels where business_id = $1`, w.a.biz); n != 2 {
		t.Fatalf("%d channels", n)
	}
	// Commission is basis points 0..10000; a manual payment method must exist.
	over := 10_001
	if _, err := w.svc.UpdateChannel(ctx, w.a.biz, w.grab, api.ChannelPatch{CommissionBP: &over}); code(err) != "online_invalid" {
		t.Fatalf("commission over 100%%: %v", err)
	}
	nope := "no_such_method"
	if _, err := w.svc.UpdateChannel(ctx, w.a.biz, w.grab, api.ChannelPatch{PaymentMethodCode: &nope, SetPaymentMethod: true}); code(err) != "online_invalid" {
		t.Fatalf("unknown payment method: %v", err)
	}
	// Defaults add the missing ones only.
	got, err := w.svc.CreateDefaults(ctx, w.a.biz)
	if err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from online_channels where archived_at is null and business_id = $1`, w.a.biz); n != 4 {
		t.Fatalf("%d active channels after defaults (%d returned)", n, len(got))
	}

	// Prices per variant: set, change, clear. Other business's variants are not found.
	p := int64(18_000)
	if _, err := w.svc.SetPrices(ctx, w.a.biz, w.gofd, []api.PriceInput{{VariantID: w.a.coffee, Price: &p}}); err != nil {
		t.Fatal(err)
	}
	p2 := int64(21_000)
	list, err := w.svc.SetPrices(ctx, w.a.biz, w.gofd, []api.PriceInput{{VariantID: w.a.coffee, Price: &p2}, {VariantID: w.a.tea, Price: &p}})
	if err != nil || len(list) != 2 {
		t.Fatalf("prices: %v %v", list, err)
	}
	list, err = w.svc.SetPrices(ctx, w.a.biz, w.gofd, []api.PriceInput{{VariantID: w.a.tea}})
	if err != nil || len(list) != 1 || list[0].Price != 21_000 {
		t.Fatalf("after clearing one: %v %v", list, err)
	}
	if _, err := w.svc.SetPrices(ctx, w.a.biz, w.gofd, []api.PriceInput{{VariantID: w.b.coffee, Price: &p}}); err == nil {
		t.Fatal("a price for a variant of another business was accepted")
	}
	neg := int64(-1)
	if _, err := w.svc.SetPrices(ctx, w.a.biz, w.gofd, []api.PriceInput{{VariantID: w.a.coffee, Price: &neg}}); code(err) != "online_invalid" {
		t.Fatalf("negative price: %v", err)
	}
	// Devices pull the channel with its prices, without the commission.
	var seen bool
	cursor := int64(0)
	for {
		page, err := w.salesWorld.svc.Pull(ctx, w.a.dev(), cursor, 500)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Changes {
			if c.Entity == api.EntityChannel && c.EntityID == w.gofd && c.Op != "archive" {
				var d map[string]any
				if err := json.Unmarshal(c.Data, &d); err != nil {
					t.Fatal(err)
				}
				if _, leaked := d["commission_bp"]; leaked {
					t.Fatal("the commission was sent to devices")
				}
				if pr, _ := d["prices"].(map[string]any); pr[w.a.coffee.String()] != float64(21_000) {
					t.Fatalf("pulled prices: %v", d["prices"])
				}
				seen = true
			}
		}
		cursor = page.Cursor
		if !page.HasMore {
			break
		}
	}
	if !seen {
		t.Fatal("the channel was not pulled")
	}
}

func TestTagAnOrderWithAChannel(t *testing.T) {
	w := newOnlineWorld(t)
	order := w.paid(t)
	ref := "GF-100"

	want(t, w.tag(t, order, w.gofd, &ref), syncapi.Applied, "")
	if n := w.count(t, w.a.biz, `select count(*) from online_order_links where order_id = $1 and channel_name = 'GoFood' and commission_bp = 1750 and external_ref = 'GF-100'`, order); n != 1 {
		t.Fatalf("link not written: %d", n)
	}
	// A resend changes nothing; a different channel on a closed order is refused (orders are never edited).
	want(t, w.tag(t, order, w.gofd, &ref), syncapi.Applied, "")
	if n := w.count(t, w.a.biz, `select count(*) from online_order_links where business_id = $1`, w.a.biz); n != 1 {
		t.Fatalf("%d links after a resend", n)
	}
	want(t, w.tag(t, order, w.grab, nil), syncapi.Rejected, "already_tagged")

	// The commission at tag time stays when the owner changes the percent later.
	bp := 500
	if _, err := w.svc.UpdateChannel(context.Background(), w.a.biz, w.gofd, api.ChannelPatch{CommissionBP: &bp}); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from online_order_links where commission_bp = 1750 and business_id = $1`, w.a.biz); n != 1 {
		t.Fatal("the commission of an earlier order changed")
	}

	// Refusals: unknown order, unknown channel, a channel of another business, bad payload.
	want(t, w.tag(t, uuid.New(), w.gofd, nil), syncapi.Rejected, "unknown_order")
	o2 := w.paid(t)
	want(t, w.tag(t, o2, uuid.New(), nil), syncapi.Rejected, "unknown_channel")
	want(t, w.tag(t, o2, w.chB, nil), syncapi.Rejected, "unknown_channel")
	want(t, w.mut(t, w.a.dev(), api.MutationTag, map[string]any{"order_id": o2}, time.Now().UTC()), syncapi.Rejected, "invalid_payload")
	tooLong := ""
	for i := 0; i < 101; i++ {
		tooLong += "x"
	}
	want(t, w.tag(t, o2, w.gofd, &tooLong), syncapi.Rejected, "invalid_payload")
	if n := w.count(t, w.a.biz, `select count(*) from online_order_links where business_id = $1`, w.a.biz); n != 1 {
		t.Fatalf("refused mutations left %d links", n)
	}

	// Permission and module switch.
	w.exec(t, w.a.biz, `update memberships set permissions_remove = array['online.accept'] where id = $1`, w.a.cashier)
	want(t, w.tag(t, o2, w.gofd, nil), syncapi.Rejected, "forbidden")
	w.exec(t, w.a.biz, `update memberships set permissions_remove = '{}' where id = $1`, w.a.cashier)
	if _, err := w.found.Modules.Disable(context.Background(), w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	want(t, w.tag(t, o2, w.gofd, nil), syncapi.Rejected, "module_not_active")
	if _, err := w.svc.Channels(context.Background(), w.a.biz, false); code(err) != "module_not_active" {
		t.Fatalf("channels served with the module off: %v", err)
	}
	if _, err := w.found.Modules.Enable(context.Background(), w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	want(t, w.tag(t, o2, w.gofd, nil), syncapi.Applied, "")
}

func TestChannelReportUsesTheOwnersCommission(t *testing.T) {
	w := newOnlineWorld(t)
	o1, o2, o3 := w.paid(t), w.paid(t), w.paid(t)
	want(t, w.tag(t, o1, w.gofd, nil), syncapi.Applied, "")
	want(t, w.tag(t, o2, w.gofd, nil), syncapi.Applied, "")
	want(t, w.tag(t, o3, w.grab, nil), syncapi.Applied, "")
	w.paid(t) // not tagged: not in the report

	from := time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02")
	to := time.Now().UTC().AddDate(0, 0, 2).Format("2006-01-02")
	r, err := w.svc.Report(context.Background(), w.a.biz, from, to, nil)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]api.ReportRow{}
	for _, row := range r.Rows {
		by[row.ChannelName] = row
	}
	// Each order is Rp55.500. 17,5% of 55.500 = 9.712,5, rounded half up per order = 9.713.
	g := by["GoFood"]
	if g.OrderCount != 2 || g.Gross != 111_000 || g.CommissionEstimate != 2*9_713 || g.Net != 111_000-2*9_713 {
		t.Fatalf("GoFood row: %+v", g)
	}
	// 20% of 55.500 = 11.100 exactly.
	b := by["GrabFood"]
	if b.OrderCount != 1 || b.CommissionEstimate != 11_100 || b.Net != 55_500-11_100 {
		t.Fatalf("GrabFood row: %+v", b)
	}
	if r.Totals.OrderCount != 3 || r.Totals.Gross != 166_500 || r.Totals.CommissionEstimate != 2*9_713+11_100 {
		t.Fatalf("totals: %+v", r.Totals)
	}
	// A range with nothing is empty; a bad or too long range is a bad request.
	empty, err := w.svc.Report(context.Background(), w.a.biz, "2020-01-01", "2020-01-02", nil)
	if err != nil || len(empty.Rows) != 0 {
		t.Fatalf("empty range: %+v %v", empty, err)
	}
	if _, err := w.svc.Report(context.Background(), w.a.biz, "2020-01-01", "2022-01-01", nil); err == nil {
		t.Fatal("a two year range was served")
	}
	// Another business sees none of it.
	other, err := w.svc.Report(context.Background(), w.b.biz, from, to, nil)
	if err != nil || len(other.Rows) != 0 {
		t.Fatalf("business b: %+v %v", other, err)
	}
	// A limited outlet scope that excludes the outlet hides the orders.
	scoped, err := w.svc.Report(context.Background(), w.a.biz, from, to, []uuid.UUID{w.a.otherOutlet})
	if err != nil || len(scoped.Rows) != 0 {
		t.Fatalf("other outlet scope: %+v %v", scoped, err)
	}
}

func TestWebhookSignatureAndIdempotency(t *testing.T) {
	w := newOnlineWorld(t)
	ctx := context.Background()
	lines := []provider.Line{{SKU: "S" + w.a.coffee.String(), Name: "Kopi", QtyMilli: 2000, UnitPrice: 18_000}, {Name: "Barang lain", QtyMilli: 1000, UnitPrice: 5_000}}

	// A bad signature leaves nothing behind, and a stale one is refused too.
	h, body := w.hook(t, "toko-a", "evt-1", lines)
	h.Set(provider.MockSignatureHeader, "t=1,v1=00")
	if err := w.svc.HandleWebhook(ctx, "mock", h, body); code(err) != "invalid_signature" {
		t.Fatalf("bad signature: %v", err)
	}
	old := w.mock.Sign(body, time.Now().Add(-time.Hour))
	h.Set(provider.MockSignatureHeader, old)
	if err := w.svc.HandleWebhook(ctx, "mock", h, body); code(err) != "invalid_signature" {
		t.Fatalf("stale signature: %v", err)
	}
	h, body = w.hook(t, "toko-a", "evt-1", lines)
	tampered := append([]byte(nil), body...)
	tampered[len(tampered)-2] ^= 1
	if err := w.svc.HandleWebhook(ctx, "mock", h, tampered); code(err) != "invalid_signature" {
		t.Fatalf("tampered body: %v", err)
	}
	if n := len(w.pendingIDs(t, w.a.biz)); n != 0 {
		t.Fatalf("%d pending after refusals", n)
	}

	// A valid one lands as one pending order, matched to the variant by SKU; the total is whole rupiah.
	if err := w.svc.HandleWebhook(ctx, "mock", h, body); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.HandleWebhook(ctx, "mock", h, body); err != nil { // a resend of the same event
		t.Fatal(err)
	}
	ids := w.pendingIDs(t, w.a.biz)
	if len(ids) != 1 {
		t.Fatalf("%d pending after a resend", len(ids))
	}
	if n := w.count(t, w.a.biz, `select count(*) from online_inbound_orders where total = 41000 and outlet_id = $1 and (lines->0->>'variant_id') = $2 and (lines->1->>'variant_id') is null`, w.a.outlet, w.a.coffee.String()); n != 1 {
		t.Fatal("inbound order not stored as expected")
	}
	// An unknown store, the wrong provider, and a store of the other business all fail closed.
	h2, body2 := w.hook(t, "toko-zzz", "evt-2", lines)
	if err := w.svc.HandleWebhook(ctx, "mock", h2, body2); code(err) != "unknown_store" {
		t.Fatalf("unknown store: %v", err)
	}
	if err := w.svc.HandleWebhook(ctx, "other", h, body); code(err) != "provider_off" {
		t.Fatalf("unknown provider: %v", err)
	}
	// Business b's store lands in business b only.
	hb, bodyb := w.hook(t, "toko-b", "evt-1", lines) // the same event id in another business is another event
	if err := w.svc.HandleWebhook(ctx, "mock", hb, bodyb); err != nil {
		t.Fatal(err)
	}
	if a, b := len(w.pendingIDs(t, w.a.biz)), len(w.pendingIDs(t, w.b.biz)); a != 1 || b != 1 {
		t.Fatalf("pending a=%d b=%d", a, b)
	}
	// Module off: the provider sees an unknown store, nothing is written.
	if _, err := w.found.Modules.Disable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	h3, body3 := w.hook(t, "toko-a", "evt-3", lines)
	if err := w.svc.HandleWebhook(ctx, "mock", h3, body3); code(err) != "unknown_store" {
		t.Fatalf("module off: %v", err)
	}
	if _, err := w.found.Modules.Enable(ctx, w.a.biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.pendingIDs(t, w.a.biz)); n != 1 {
		t.Fatalf("%d pending after the module-off event", n)
	}
	// An archived or disconnected channel stops receiving.
	arch := true
	if _, err := w.svc.UpdateChannel(ctx, w.a.biz, w.gofd, api.ChannelPatch{Archived: &arch}); err != nil {
		t.Fatal(err)
	}
	h4, body4 := w.hook(t, "toko-a", "evt-4", lines)
	if err := w.svc.HandleWebhook(ctx, "mock", h4, body4); code(err) != "unknown_store" {
		t.Fatalf("archived channel: %v", err)
	}
}

func TestWebhookProviderOff(t *testing.T) {
	w := newOnlineWorld(t)
	off := onlineorders.NewService(tenant.New(w.d.App), w.found.Modules, platform.Business{}, onlineorders.Options{Now: time.Now})
	h, body := w.hook(t, "toko-a", "evt-1", []provider.Line{{Name: "x", QtyMilli: 1000, UnitPrice: 1}})
	if err := off.HandleWebhook(context.Background(), "mock", h, body); code(err) != "provider_off" {
		t.Fatalf("flag off: %v", err)
	}
	if _, err := off.Simulate(context.Background(), w.a.biz, w.gofd, provider.Simulated{Lines: []provider.Line{{Name: "x", QtyMilli: 1000, UnitPrice: 1}}}); code(err) != "provider_off" {
		t.Fatalf("simulate with the flag off: %v", err)
	}
}

func TestSimulatorAndDecision(t *testing.T) {
	w := newOnlineWorld(t)
	ctx := context.Background()
	if _, err := w.svc.Simulate(ctx, w.a.biz, w.grab, provider.Simulated{Lines: []provider.Line{{Name: "x", QtyMilli: 1000, UnitPrice: 5000}}}); code(err) != "online_invalid" {
		t.Fatalf("a channel with no connection: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := w.svc.Simulate(ctx, w.a.biz, w.gofd, provider.Simulated{ExternalRef: "SIM", Lines: []provider.Line{{SKU: "S" + w.a.tea.String(), Name: "Teh", QtyMilli: 1000, UnitPrice: 20_000}}}); err != nil {
			t.Fatal(err)
		}
	}
	ids := w.pendingIDs(t, w.a.biz)
	if len(ids) != 2 {
		t.Fatalf("%d pending", len(ids))
	}
	// The tablet of the receiving outlet pulls them; another outlet does not.
	pulled := func(d syncapi.Device) int {
		n, cursor := 0, int64(0)
		for {
			page, err := w.salesWorld.svc.Pull(ctx, d, cursor, 500)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range page.Changes {
				if c.Entity == api.EntityInbound && c.Op != "archive" {
					n++
				}
			}
			cursor = page.Cursor
			if !page.HasMore {
				return n
			}
		}
	}
	if n := pulled(w.a.dev()); n != 2 {
		t.Fatalf("receiving outlet pulled %d", n)
	}
	if n := pulled(syncapi.Device{BusinessID: w.a.biz, OutletID: w.a.otherOutlet, ID: uuid.New(), Role: syncapi.RoleCashier}); n != 0 {
		t.Fatalf("another outlet pulled %d", n)
	}

	// Accept one with a paid order: decision applied, then a repeat is a no-op review, never a double.
	order := w.paid(t)
	want(t, w.tag(t, order, w.gofd, nil), syncapi.Applied, "")
	want(t, w.decide(t, ids[0], "accepted", &order), syncapi.Applied, "")
	if n := w.count(t, w.a.biz, `select count(*) from online_inbound_orders where id = $1 and status = 'accepted' and order_id = $2`, ids[0], order); n != 1 {
		t.Fatal("accepted decision not stored")
	}
	if res := w.decide(t, ids[0], "rejected", nil); res.Outcome == syncapi.Applied && res.Code == "" {
		t.Logf("second decision outcome: %+v", res)
	}
	if n := w.count(t, w.a.biz, `select count(*) from online_inbound_orders where id = $1 and status = 'accepted'`, ids[0]); n != 1 {
		t.Fatal("a second decision changed the first")
	}
	// Reject the other without an order. Accepting needs an order.
	want(t, w.decide(t, ids[1], "accepted", nil), syncapi.Rejected, "invalid_payload")
	want(t, w.decide(t, ids[1], "rejected", nil), syncapi.Applied, "")
	want(t, w.decide(t, uuid.New(), "rejected", nil), syncapi.Rejected, "unknown_inbound")
	want(t, w.decide(t, ids[1], "maybe", nil), syncapi.Rejected, "invalid_payload")
	if left := w.pendingIDs(t, w.a.biz); len(left) != 0 {
		t.Fatalf("%d still pending", len(left))
	}
}

// Isolation as pos_app (not as the table owner): a business sees only its own channels, prices, links and inbound orders.
func TestOnlineOrdersAreIsolatedBetweenBusinesses(t *testing.T) {
	w := newOnlineWorld(t)
	ctx := context.Background()
	order := w.paid(t)
	want(t, w.tag(t, order, w.gofd, nil), syncapi.Applied, "")
	p := int64(1000)
	if _, err := w.svc.SetPrices(ctx, w.a.biz, w.gofd, []api.PriceInput{{VariantID: w.a.coffee, Price: &p}}); err != nil {
		t.Fatal(err)
	}
	h, body := w.hook(t, "toko-a", "evt-iso", []provider.Line{{Name: "x", QtyMilli: 1000, UnitPrice: 1}})
	if err := w.svc.HandleWebhook(ctx, "mock", h, body); err != nil {
		t.Fatal(err)
	}

	if err := tenant.New(w.d.App).ReadTx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		var channels, prices, links, inbound int
		if err := tx.QueryRow(ctx, `select (select count(*) from online_channels where id = $1), (select count(*) from online_channel_prices where channel_id = $1),
			(select count(*) from online_order_links where order_id = $2), (select count(*) from online_inbound_orders)`, w.gofd, order).Scan(&channels, &prices, &links, &inbound); err != nil {
			return err
		}
		if channels+prices+links != 0 || inbound != 0 {
			t.Errorf("business b reads %d channels, %d prices, %d links, %d inbound of business a", channels, prices, links, inbound)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// By id, business b cannot change or read what is business a's.
	nm := "x"
	if _, err := w.svc.UpdateChannel(ctx, w.b.biz, w.gofd, api.ChannelPatch{Name: &nm}); code(err) != "channel_not_found" {
		t.Fatalf("business b renamed a channel of business a: %v", err)
	}
	if _, err := w.svc.Prices(ctx, w.b.biz, w.gofd); code(err) != "channel_not_found" {
		t.Fatalf("business b read prices of business a: %v", err)
	}
	// The lookup function used by the webhook is not a way to read the table: without the setting it returns nothing.
	if err := tenant.New(w.d.App).Tx(ctx, w.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from online_channels where provider_store_ref = 'toko-a'`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("business b sees the store reference of business a")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A store reference is only a claim: another business typing it gets nothing, and a notification without the
// connect code of the owning channel is refused with the same answer as for an unknown store.
func TestStoreClaimNeedsTheConnectCode(t *testing.T) {
	w := newOnlineWorld(t)
	ctx := context.Background()
	lines := []provider.Line{{Name: "Kopi", QtyMilli: 1000, UnitPrice: 15_000}}

	// Business b claims "toko-a" too (no uniqueness error, nothing to learn about a).
	thief := uuid.New()
	if _, err := w.svc.CreateChannel(ctx, w.b.biz, api.ChannelInput{ID: thief, Name: "Curian"}); err != nil {
		t.Fatal(err)
	}
	prov, ref := provider.MockCode, "toko-a"
	if _, err := w.svc.UpdateChannel(ctx, w.b.biz, thief, api.ChannelPatch{ProviderCode: &prov, ProviderStoreRef: &ref, SetProvider: true,
		InboundOutletID: &w.b.outlet, SetInboundOutlet: true}); err != nil {
		t.Fatalf("a claim on a used reference was refused: %v", err)
	}
	send := func(connect, event string) error {
		body, _ := json.Marshal(provider.MockNotification{EventID: event, StoreRef: "toko-a", ConnectCode: connect, Lines: lines, OccurredAt: time.Now().UTC()})
		h := http.Header{}
		h.Set(provider.MockSignatureHeader, w.mock.Sign(body, time.Now()))
		return w.svc.HandleWebhook(ctx, "mock", h, body)
	}
	for _, c := range []string{"", "deadbeef", w.mock.ConnectCode(w.gofd, "toko-lain")} {
		if err := send(c, "e-"+c); code(err) != "unknown_store" {
			t.Fatalf("code %q: %v", c, err)
		}
	}
	if err := send(w.mock.ConnectCode(w.gofd, "toko-a"), "e-ok"); err != nil {
		t.Fatal(err)
	}
	if a, b := len(w.pendingIDs(t, w.a.biz)), len(w.pendingIDs(t, w.b.biz)); a != 1 || b != 0 {
		t.Fatalf("pending a=%d b=%d", a, b)
	}
	// The owner sees the code to give the provider; the claimant's code differs.
	list, err := w.svc.Channels(ctx, w.a.biz, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == w.gofd && (c.ProviderConnectCode == nil || *c.ProviderConnectCode != w.mock.ConnectCode(w.gofd, "toko-a")) {
			t.Fatalf("connect code not shown: %+v", c)
		}
	}
	if w.mock.ConnectCode(thief, "toko-a") == w.mock.ConnectCode(w.gofd, "toko-a") {
		t.Fatal("two channels share a connect code")
	}
}
