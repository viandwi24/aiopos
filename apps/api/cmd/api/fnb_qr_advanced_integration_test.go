//go:build integration

package main

// PAR-11 QR Order lanjutan (docs/specs/modules/fnb-qr-order.md): token lifetime, sold-out and chosen categories,
// pay now with the mock QRIS provider through the real webhook path, and isolation of the new tables.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/payments"
	paymentsapi "pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	platformcore "pos/api/internal/core/platform"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/fnbqrorder"
	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

func qrPtr[T any](v T) *T { return &v }

func (w *qrWorld) productOf(t *testing.T, variant uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	w.scan(t, w.a.biz, `select product_id from product_variants where id = $1`, &id, variant)
	return id
}

func TestQrTokenLifetime(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()
	clock := &qrisClock{}
	svc := fnbqrorder.NewService(tenant.New(w.d.App), w.found.Modules, clock.now)

	// Without a lifetime a token never expires; a value outside 3, 6, 12, 24 is refused.
	wantProblem(t, svc.UpdateSettings(ctx, w.a.biz, api.SettingsPatch{TokenTTLHours: qrPtr(5)}), "invalid_payload")
	if err := svc.UpdateSettings(ctx, w.a.biz, api.SettingsPatch{TokenTTLHours: qrPtr(3)}); err != nil {
		t.Fatal(err)
	}
	// A request sent while the QR is alive.
	first := w.order(w.a.tea, 1)
	if _, err := svc.Submit(ctx, w.tok1, first); err != nil {
		t.Fatal(err)
	}
	clock.add(2 * time.Hour)
	if _, err := svc.Menu(ctx, w.tok1); err != nil {
		t.Fatalf("menu inside the lifetime: %v", err)
	}
	clock.add(2 * time.Hour) // 4 hours: past 3
	_, err := svc.Menu(ctx, w.tok1)
	wantProblem(t, err, "qr_expired")
	_, err = svc.Submit(ctx, w.tok1, w.order(w.a.tea, 1))
	wantProblem(t, err, "qr_expired")
	// A resend of the request sent before expiry still answers, and the guest still reads its status.
	if again, err := svc.Submit(ctx, w.tok1, first); err != nil || again.ID != first.ID {
		t.Fatalf("resend after expiry: %+v %v", again, err)
	}
	if st, err := svc.Status(ctx, w.tok1, first.ID); err != nil || st.Status != api.StatusPending {
		t.Fatalf("status after expiry: %+v %v", st, err)
	}
	// An unknown token is still just "unknown": expiry tells nothing about other tokens.
	_, err = svc.Menu(ctx, strings.Repeat("A", api.TokenLen))
	wantProblem(t, err, "qr_not_found")

	// The admin sees the table expired; "Ganti QR" makes a new token that works.
	ov, err := svc.Overview(ctx, w.a.biz, []uuid.UUID{w.a.outlet})
	if err != nil || ov.Settings.TokenTTLHours != 3 {
		t.Fatalf("overview %+v %v", ov.Settings, err)
	}
	for _, x := range ov.Tables {
		if x.TableID == w.t1 && (!x.Expired || x.ExpiresAt == nil) {
			t.Fatalf("table 1 not shown expired: %+v", x)
		}
	}
	rot, err := svc.Rotate(ctx, w.a.biz, auth.ScopeAll(), w.t1)
	// (rotated_at is the database's clock, which the test's skewed service clock is four hours ahead of.)
	if err != nil || rot.Token == w.tok1 || rot.ExpiresAt == nil {
		t.Fatalf("rotate %+v %v", rot, err)
	}
	if _, err := w.qr.Menu(ctx, rot.Token); err != nil {
		t.Fatalf("new token: %v", err)
	}
	// Unlimited again.
	if err := svc.UpdateSettings(ctx, w.a.biz, api.SettingsPatch{TokenTTLHours: qrPtr(0)}); err != nil {
		t.Fatal(err)
	}
	clock.add(48 * time.Hour)
	if _, err := svc.Menu(ctx, rot.Token); err != nil {
		t.Fatalf("unlimited lifetime expired: %v", err)
	}
}

// A new bill at a table with an expired token gives the table a new token (event table.status_changed).
func TestQrTokenRenewsWhenANewBillStarts(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()
	if err := w.qr.UpdateSettings(ctx, w.a.biz, api.SettingsPatch{TokenTTLHours: qrPtr(3)}); err != nil {
		t.Fatal(err)
	}
	w.exec(t, w.a.biz, `update fnb_qr_tables set rotated_at = now() - interval '5 hours' where table_id in ($1, $2)`, w.t1, w.t2)
	at := time.Now().UTC().Add(-time.Minute)
	bill, _ := w.saveOpen(t, at)
	want(t, w.set(t, bill, at, w.t1), syncapi.Applied, "")
	settle(t, w.found, w.d.Owner, w.a.biz, w.b.biz)
	_, err := w.qr.Menu(ctx, w.tok1)
	wantProblem(t, err, "qr_not_found") // the old token is gone: replaced
	var fresh, other string
	w.scan(t, w.a.biz, `select token from fnb_qr_tables where table_id = $1`, &fresh, w.t1)
	w.scan(t, w.a.biz, `select token from fnb_qr_tables where table_id = $1`, &other, w.t2)
	if fresh == w.tok1 || other != w.tok2 {
		t.Fatalf("t1 token %q (was %q), t2 token %q (was %q)", fresh, w.tok1, other, w.tok2)
	}
	if _, err := w.qr.Menu(ctx, fresh); err != nil {
		t.Fatalf("new token: %v", err)
	}
	// A second bill at the same table does not rotate it again.
	bill2, _ := w.saveOpen(t, at)
	want(t, w.set(t, bill2, at, w.t1), syncapi.Applied, "")
	settle(t, w.found, w.d.Owner, w.a.biz, w.b.biz)
	if _, err := w.qr.Menu(ctx, fresh); err != nil {
		t.Fatalf("second bill rotated the token: %v", err)
	}
}

func TestQrSoldOutAndChosenCategories(t *testing.T) {
	w := newQrWorld(t)
	ctx := context.Background()
	teaProduct := w.productOf(t, w.a.tea)
	cat, other := uuid.New(), uuid.New()
	w.exec(t, w.a.biz, `insert into categories (id, business_id, name) values ($1, $2, 'Minuman'), ($3, $2, 'Makanan')`, cat, w.a.biz, other)
	w.exec(t, w.a.biz, `update products set category_id = $1 where id = $2`, cat, teaProduct)

	menuHas := func(product uuid.UUID) bool {
		m, err := w.qr.Menu(ctx, w.tok1)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range m.Products {
			if p.ID == product {
				return true
			}
		}
		return false
	}
	if !menuHas(teaProduct) {
		t.Fatal("the product is not on the menu to begin with")
	}

	// "Habis": off the menu and refused, and back again. A product of another business is not found.
	if err := w.qr.SetAvailable(ctx, w.a.biz, w.a.cashier, teaProduct, false); err != nil {
		t.Fatal(err)
	}
	if menuHas(teaProduct) {
		t.Fatal("a sold-out product is on the menu")
	}
	_, err := w.qr.Submit(ctx, w.tok1, w.order(w.a.tea, 1))
	wantProblem(t, err, "unknown_item")
	wantProblem(t, w.qr.SetAvailable(ctx, w.a.biz, w.a.cashier, w.productOf2(t), false), "product_not_found")
	if err := w.qr.SetAvailable(ctx, w.a.biz, w.a.cashier, teaProduct, true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.qr.Submit(ctx, w.tok1, w.order(w.a.tea, 1)); err != nil {
		t.Fatalf("back on the menu: %v", err)
	}

	// Chosen categories: needs at least one, only active ones; then only those products are on the menu and orderable.
	wantProblem(t, w.qr.UpdateSettings(ctx, w.a.biz, api.SettingsPatch{CategoryFilter: qrPtr(true)}), "invalid_payload")
	wantProblem(t, w.qr.UpdateSettings(ctx, w.a.biz, api.SettingsPatch{CategoryFilter: qrPtr(true), CategoryIDs: &[]uuid.UUID{uuid.New()}}), "invalid_payload")
	if err := w.qr.UpdateSettings(ctx, w.a.biz, api.SettingsPatch{CategoryFilter: qrPtr(true), CategoryIDs: &[]uuid.UUID{other}}); err != nil {
		t.Fatal(err)
	}
	if menuHas(teaProduct) {
		t.Fatal("a product outside the chosen categories is on the menu")
	}
	m, _ := w.qr.Menu(ctx, w.tok1)
	if len(m.Categories) != 1 || m.Categories[0].ID != other || len(m.Products) != 0 {
		t.Fatalf("menu %+v", m)
	}
	_, err = w.qr.Submit(ctx, w.tok1, w.order(w.a.tea, 1))
	wantProblem(t, err, "unknown_item")
	if err := w.qr.UpdateSettings(ctx, w.a.biz, api.SettingsPatch{CategoryIDs: &[]uuid.UUID{cat, other}}); err != nil {
		t.Fatal(err)
	}
	if !menuHas(teaProduct) {
		t.Fatal("the chosen category's product is missing")
	}
	// Everything again.
	if err := w.qr.UpdateSettings(ctx, w.a.biz, api.SettingsPatch{CategoryFilter: qrPtr(false)}); err != nil {
		t.Fatal(err)
	}
	ov, err := w.qr.Overview(ctx, w.a.biz, nil)
	if err != nil || len(ov.Settings.CategoryIDs) != 2 || len(ov.Categories) < 2 || len(ov.Products) < 2 {
		t.Fatalf("overview %+v %v", ov, err)
	}
}

// productOf2 is a product id that belongs to the other business.
func (w *qrWorld) productOf2(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	w.scan(t, w.b.biz, `select product_id from product_variants where id = $1`, &id, w.b.coffee)
	return id
}

type payRig struct {
	*qrWorld
	svc    *fnbqrorder.Service
	intent *payments.IntentService
	clock  *qrisClock
}

func newPayRig(t *testing.T, withProvider bool) *payRig {
	t.Helper()
	w := newQrWorld(t)
	clock := &qrisClock{}
	run := tenant.New(w.d.App)
	opt := payments.IntentOptions{Now: clock.now}
	if withProvider {
		opt.Provider = provider.Mock{Secret: []byte(qrisSecret), Now: clock.now}
		opt.Simulator = true
	}
	intents := payments.NewIntents(run, opt)
	enableQRIS(t, w.salesWorld, w.a)
	return &payRig{qrWorld: w, intent: intents, clock: clock,
		svc: fnbqrorder.NewService(run, w.found.Modules, clock.now, fnbqrorder.WithPayments(intents, intents, platformcore.NewSettings(run)))}
}

func (r *payRig) payNow(t *testing.T) {
	t.Helper()
	if err := r.svc.UpdateSettings(context.Background(), r.a.biz, api.SettingsPatch{PayMode: qrPtr(api.PayNow)}); err != nil {
		t.Fatal(err)
	}
}

func TestQrPayNowNeedsAProviderAndAQrisMethod(t *testing.T) {
	none := newPayRig(t, false)
	ctx := context.Background()
	wantProblem(t, none.svc.UpdateSettings(ctx, none.a.biz, api.SettingsPatch{PayMode: qrPtr(api.PayNow)}), "pay_now_unavailable")
	if ov, err := none.svc.Overview(ctx, none.a.biz, nil); err != nil || ov.PayNowAvailable || ov.Settings.PayMode != api.PayLater {
		t.Fatalf("overview %+v %v", ov, err)
	}

	r := newPayRig(t, true)
	r.exec(t, r.a.biz, `update payment_methods set enabled = false where business_id = $1 and kind = 'qris'`, r.a.biz)
	wantProblem(t, r.svc.UpdateSettings(ctx, r.a.biz, api.SettingsPatch{PayMode: qrPtr(api.PayNow)}), "pay_now_unavailable")
	enableQRIS(t, r.salesWorld, r.a)
	r.payNow(t)
	if m, err := r.svc.Menu(ctx, r.tok1); err != nil || m.PayMode != api.PayNow {
		t.Fatalf("menu %+v %v", m, err)
	}
	// The provider going away turns the page back to "bayar nanti" without touching the saved choice.
	if m, err := none.svc.Menu(ctx, none.tok1); err != nil || m.PayMode != api.PayLater {
		t.Fatalf("menu without a provider %+v %v", m, err)
	}
}

func TestQrPayNowFromOrderToPaidBill(t *testing.T) {
	r := newPayRig(t, true)
	ctx := context.Background()
	r.payNow(t)
	// 10% tax and 5% service charge on dine-in (rates of the business now), rounding none.
	r.exec(t, r.a.biz, `update business_settings set tax_rate_bp = 1000, service_charge_bp = 500, service_order_types = '{dine_in}', order_types_enabled = true, rounding_mode = 'none' where business_id = $1`, r.a.biz)

	in := r.order(r.a.tea, 2) // 2 x Rp20.000 = Rp40.000
	got, err := r.svc.Submit(ctx, r.tok1, in)
	if err != nil || got.Status != api.StatusPending || got.Payment == nil || got.Payment.Status != api.PaymentAwaiting {
		t.Fatalf("submit %+v %v", got, err)
	}
	// 40.000 + service 2.000 + tax 10% of 42.000 (service is taxed only when the business says so; here not) ...
	if got.Subtotal != 40000 || got.Payment.Total != got.Subtotal+got.Payment.ServiceCharge+got.Payment.Tax+got.Payment.Rounding ||
		got.Payment.ServiceCharge != 2000 || got.Payment.Total <= got.Subtotal {
		t.Fatalf("quote %+v", got.Payment)
	}
	if !strings.HasPrefix(got.Payment.QRPayload, "MOCK-QRIS|") || got.Payment.ExpiresAt == nil || !got.Payment.Simulator {
		t.Fatalf("charge %+v", got.Payment)
	}
	total := got.Payment.Total
	// A resend is the same request with the same QR.
	if again, err := r.svc.Submit(ctx, r.tok1, in); err != nil || again.Payment == nil || again.Payment.Total != total {
		t.Fatalf("resend %+v %v", again, err)
	}
	// Not paid yet: the till does not see it, and cannot accept it.
	if p := r.pulledQr(t)[in.ID]; p != nil {
		t.Fatalf("an unpaid request is pulled: %+v", p)
	}
	at := time.Now().UTC().Add(-time.Minute)
	var billID, intentID uuid.UUID
	r.scan(t, r.a.biz, `select bill_id from fnb_qr_orders where id = $1`, &billID, in.ID)
	r.scan(t, r.a.biz, `select intent_id from fnb_qr_orders where id = $1`, &intentID, in.ID)
	res := r.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "accept", "order_id": billID}, at)
	if res.Outcome != syncapi.Rejected || res.Code != api.RejectNotPaid {
		t.Fatalf("accept before paid: %+v", res)
	}
	// The intent is for the bill the server fixed, in the outlet of the table, for the quoted total.
	it, err := r.intent.Get(ctx, paymentsapi.Device{BusinessID: r.a.biz}, intentID)
	if err != nil || it.OrderID != billID || it.OutletID != r.a.outlet || it.Amount != total || it.Status != "pending" {
		t.Fatalf("intent %+v %v", it, err)
	}

	// The guest pays (the mock's button, through the signed webhook path).
	paid, err := r.svc.SimulatePay(ctx, r.tok1, in.ID)
	if err != nil || paid.Payment == nil || paid.Payment.Status != api.PaymentPaid || paid.Payment.QRPayload != "" {
		t.Fatalf("paid %+v %v", paid, err)
	}
	// A table's token cannot simulate the order of another table.
	_, err = r.svc.SimulatePay(ctx, r.tok2, in.ID)
	wantProblem(t, err, "qr_order_not_found")

	// The till now sees it with what it needs to make the bill and pay it.
	p := r.pulledPay(t)[in.ID]
	if p == nil || p.BillID != billID || p.IntentID != intentID || p.Total != total || p.MethodCode != "qris" {
		t.Fatalf("pulled pay %+v", p)
	}
	// Accepting as any other bill is refused; as the fixed bill it works.
	other, op := openBill(r.a, "dine_in", at)
	want(t, r.mut(t, r.a.dev(), "order.save_open", op, at), syncapi.Applied, "")
	res = r.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "accept", "order_id": other}, at)
	if res.Outcome != syncapi.Rejected || res.Code != api.RejectBillMismatch {
		t.Fatalf("accept as another bill: %+v", res)
	}
	_, bp := openBill(r.a, "dine_in", at)
	bp["order"].(map[string]any)["id"] = billID
	for _, l := range bp["lines"].([]map[string]any) {
		l["order_id"] = billID
	}
	want(t, r.mut(t, r.a.dev(), "order.save_open", bp, at), syncapi.Applied, "")
	want(t, r.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "accept", "order_id": billID}, at), syncapi.Applied, "")
	if p := r.pulledQr(t)[in.ID]; p != nil {
		t.Fatalf("an accepted request is still pulled: %+v", p)
	}
	// The captured intent is still unused money for the bill: the till pays with it (core/sales/qris.go claims it for
	// this order only).
	if n := r.count(t, r.a.biz, `select count(*) from payment_intents where id = $1 and status = 'captured' and payment_id is null`, intentID); n != 1 {
		t.Fatalf("captured intent state: %d", n)
	}
}

func TestQrPayNowEndsWhenTheChargeLapses(t *testing.T) {
	r := newPayRig(t, true)
	ctx := context.Background()
	r.payNow(t)
	in := r.order(r.a.tea, 1)
	if _, err := r.svc.Submit(ctx, r.tok1, in); err != nil {
		t.Fatal(err)
	}
	r.clock.add(paymentsapi.DefaultIntentTTL + time.Minute)
	st, err := r.svc.Status(ctx, r.tok1, in.ID)
	if err != nil || st.Status != api.StatusRejected || st.Reason == "" {
		t.Fatalf("status after the charge expired %+v %v", st, err)
	}
	if p := r.pulledQr(t)[in.ID]; p != nil {
		t.Fatalf("a lapsed request is pulled: %+v", p)
	}
}

// A guest who pays and closes the page still reaches the till: another guest's poll (or the admin page) moves it on.
func TestQrPaidRequestsAreReconciledByOthers(t *testing.T) {
	r := newPayRig(t, true)
	ctx := context.Background()
	r.payNow(t)
	a, b := r.order(r.a.tea, 1), r.order(r.a.tea, 1)
	if _, err := r.svc.Submit(ctx, r.tok1, a); err != nil {
		t.Fatal(err)
	}
	pb, err := r.svc.Submit(ctx, r.tok2, b)
	if err != nil {
		t.Fatal(err)
	}
	var intentID uuid.UUID
	r.scan(t, r.a.biz, `select intent_id from fnb_qr_orders where id = $1`, &intentID, a.ID)
	if _, err := r.intent.Simulate(ctx, r.a.biz, intentID, "paid", nil); err != nil { // paid on the guest's phone, page closed
		t.Fatal(err)
	}
	if p := r.pulledPay(t)[a.ID]; p != nil {
		t.Fatalf("pulled before anyone asked: %+v", p)
	}
	if _, err := r.svc.Status(ctx, r.tok2, pb.ID); err != nil { // the other table's guest polls
		t.Fatal(err)
	}
	if p := r.pulledPay(t)[a.ID]; p == nil {
		t.Fatal("the paid request did not reach the till")
	}
}

func TestQrPayNowOffMeansSimulateIsNotFound(t *testing.T) {
	r := newPayRig(t, false)
	ctx := context.Background()
	in := r.order(r.a.tea, 1)
	if _, err := r.svc.Submit(ctx, r.tok1, in); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SimulatePay(ctx, r.tok1, in.ID); err == nil {
		t.Fatal("simulate-pay worked without a provider")
	}
}

type paidPull struct {
	BillID     uuid.UUID `json:"bill_id"`
	IntentID   uuid.UUID `json:"intent_id"`
	MethodCode string    `json:"method_code"`
	Total      int64     `json:"total"`
	// Pricing is the rates the guest's total was quoted with (PAR-16): the till prices the bill with these.
	Pricing json.RawMessage `json:"pricing"`
}

// pulledPay is the `pay` block of the pulled fnb_qr_order entities (nil: the request is not pulled or has none).
func (w *qrWorld) pulledPay(t *testing.T) map[uuid.UUID]*paidPull {
	t.Helper()
	out := map[uuid.UUID]*paidPull{}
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
				delete(out, c.EntityID)
				continue
			}
			var d struct {
				Pay *paidPull `json:"pay"`
			}
			if err := json.Unmarshal(c.Data, &d); err != nil {
				t.Fatal(err)
			}
			if d.Pay != nil {
				out[c.EntityID] = d.Pay
			} else {
				delete(out, c.EntityID)
			}
		}
		if page.Cursor == cursor || len(page.Changes) == 0 {
			return out
		}
		cursor = page.Cursor
	}
}

// PAR-11 review: a guest who pays and closes the phone reaches the till with no one polling (the intent event moves the
// request on), and the till cannot reject a request whose money was taken.
func TestQrPayNowPaidReachesTheTillWithoutPolling(t *testing.T) {
	r := newPayRig(t, true)
	ctx := context.Background()
	r.payNow(t)
	in := r.order(r.a.tea, 1)
	if _, err := r.svc.Submit(ctx, r.tok1, in); err != nil {
		t.Fatal(err)
	}
	var intentID uuid.UUID
	r.scan(t, r.a.biz, `select intent_id from fnb_qr_orders where id = $1`, &intentID, in.ID)
	if _, err := r.intent.Simulate(ctx, r.a.biz, intentID, "paid", nil); err != nil {
		t.Fatal(err)
	}
	if p := r.pulledPay(t)[in.ID]; p != nil {
		t.Fatalf("pulled before the event was delivered: %+v", p)
	}
	settle(t, r.found, r.d.Owner, r.a.biz)
	p := r.pulledPay(t)[in.ID]
	if p == nil || p.IntentID != intentID {
		t.Fatalf("the paid request did not reach the till without polling: %+v", p)
	}
	// Rejecting money already taken is refused (no refund path yet).
	at := time.Now().UTC().Add(-time.Minute)
	res := r.resolve(t, map[string]any{"qr_order_id": in.ID, "decision": "reject", "reason": "salah"}, at)
	if res.Outcome != syncapi.Rejected || res.Code != api.RejectAlreadyPaid {
		t.Fatalf("reject a paid request: %+v", res)
	}
}

// A guest paying keeps the status page: the token of the table is not rotated under a pay-now request in flight.
func TestQrTokenIsNotRotatedUnderAPayingGuest(t *testing.T) {
	r := newPayRig(t, true)
	ctx := context.Background()
	r.payNow(t)
	in := r.order(r.a.tea, 1)
	if _, err := r.svc.Submit(ctx, r.tok1, in); err != nil {
		t.Fatal(err)
	}
	if err := r.qr.UpdateSettings(ctx, r.a.biz, api.SettingsPatch{TokenTTLHours: qrPtr(3)}); err != nil {
		t.Fatal(err)
	}
	r.exec(t, r.a.biz, `update fnb_qr_tables set rotated_at = now() - interval '5 hours' where table_id in ($1, $2)`, r.t1, r.t2)
	at := time.Now().UTC().Add(-time.Minute)
	bill, _ := r.saveOpen(t, at)
	want(t, r.set(t, bill, at, r.t1), syncapi.Applied, "")
	settle(t, r.found, r.d.Owner, r.a.biz)
	if _, err := r.svc.Status(ctx, r.tok1, in.ID); err != nil {
		t.Fatalf("the old token stopped working while the guest was paying: %v", err)
	}
}
