//go:build integration

package main

// CORE-17 and US-064: a device asks for a QRIS intent, the (mock) provider's signed webhook marks
// it paid, the device pushes the sale with a qris payment naming the intent, and money that no sale
// uses becomes an orphan payment the owner links or marks refunded. Real Postgres as pos_app.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/payments"
	paymentsapi "pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/stream"
	"pos/api/internal/platform/tenant"
)

type qrisClock struct {
	mu  sync.Mutex
	off time.Duration
}

func (c *qrisClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return time.Now().Add(c.off) }
func (c *qrisClock) add(d time.Duration) {
	c.mu.Lock()
	c.off += d
	c.mu.Unlock()
}

// sameCode compares API problem codes (an error with its own detail is a new value).
func sameCode(err error, want apperr.Coded) bool {
	var c apperr.Coded
	return errors.As(err, &c) && c.Code() == want.Code()
}

const qrisSecret = "test-mock-webhook-secret-0123456789"

func newQRIS(t *testing.T) (*salesWorld, *payments.IntentService, provider.Mock, *qrisClock) {
	t.Helper()
	w := newSalesWorld(t)
	clock := &qrisClock{}
	mock := provider.Mock{Secret: []byte(qrisSecret), Now: clock.now}
	svc := payments.NewIntents(tenant.New(w.d.App), payments.IntentOptions{Provider: mock, Simulator: true, Now: clock.now})
	return w, svc, mock, clock
}

func qrisDev(sh tenantShop) paymentsapi.Device {
	return paymentsapi.Device{BusinessID: sh.biz, OutletID: sh.outlet, DeviceID: sh.device}
}

func enableQRIS(t *testing.T, w *salesWorld, sh tenantShop) {
	t.Helper()
	w.exec(t, sh.biz, `update payment_methods set enabled = true where business_id = $1 and code = 'qris'`, sh.biz)
}

func newIntent(t *testing.T, svc *payments.IntentService, sh tenantShop, order uuid.UUID, amount int64) paymentsapi.Intent {
	t.Helper()
	it, created, err := svc.Create(context.Background(), qrisDev(sh), paymentsapi.CreateIntent{
		ID: uuid.Must(uuid.NewV7()), OrderID: order, ActorID: sh.cashier, MethodCode: "qris", Amount: amount})
	if err != nil || !created || it.Status != "pending" || !strings.HasPrefix(it.QRPayload, "MOCK-QRIS|") || it.ProviderRef == "" {
		t.Fatalf("create intent: %+v created=%v err=%v", it, created, err)
	}
	return it
}

func signedWebhook(t *testing.T, mock provider.Mock, n provider.MockNotification, at time.Time) (http.Header, []byte) {
	t.Helper()
	body, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, mock.Sign(body, at))
	return h, body
}

// qrisSale is the standard Rp55.500 sale paid entirely by QRIS through intent.
func qrisSale(sh tenantShop, it paymentsapi.Intent, amount int64) *sale {
	intent := it.ID
	s := sh.sale()
	// The sale is the order the intent was made for (an intent pays only that order).
	s.order["id"] = it.OrderID
	for _, l := range s.lines {
		l["order_id"] = it.OrderID
	}
	s.payments = []map[string]any{{"id": uuid.New(), "order_id": it.OrderID, "method_code": "qris", "status": "captured",
		"amount": amount, "intent_id": intent, "created_at": s.order["created_at"]}}
	return s
}

func TestQRISIntentWebhookAndSale(t *testing.T) {
	w, svc, mock, clock := newQRIS(t)
	ctx := context.Background()
	order := uuid.New()

	// QRIS starts switched off for every business (0026).
	_, _, err := svc.Create(ctx, qrisDev(w.a), paymentsapi.CreateIntent{ID: uuid.New(), OrderID: order, ActorID: w.a.cashier, MethodCode: "qris", Amount: 55500})
	if !sameCode(err, paymentsapi.ErrMethodUnsupported) {
		t.Fatalf("qris off: %v", err)
	}
	enableQRIS(t, w, w.a)
	enableQRIS(t, w, w.b)
	if _, _, err := svc.Create(ctx, qrisDev(w.a), paymentsapi.CreateIntent{ID: uuid.New(), OrderID: order, ActorID: w.a.disabled, MethodCode: "qris", Amount: 55500}); !sameCode(err, paymentsapi.ErrUnknownActor) {
		t.Fatalf("disabled actor: %v", err)
	}

	// Listen to the stream channel: the status change reaches the creating device.
	conn, err := w.d.Owner.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "listen "+stream.Channel); err != nil {
		t.Fatal(err)
	}

	in := paymentsapi.CreateIntent{ID: uuid.Must(uuid.NewV7()), OrderID: order, ActorID: w.a.cashier, MethodCode: "qris", Amount: 55500}
	it, created, err := svc.Create(ctx, qrisDev(w.a), in)
	if err != nil || !created || it.Status != "pending" || it.ExpiresAt.Sub(clock.now()) < 14*time.Minute {
		t.Fatalf("create: %+v %v %v", it, created, err)
	}
	again, created, err := svc.Create(ctx, qrisDev(w.a), in)
	if err != nil || created || again.ID != it.ID || again.QRPayload != it.QRPayload {
		t.Fatalf("resend: %+v %v %v", again, created, err)
	}
	in2 := in
	in2.Amount = 1000
	if _, _, err := svc.Create(ctx, qrisDev(w.a), in2); !sameCode(err, paymentsapi.ErrIntentConflict) {
		t.Fatalf("same id other amount: %v", err)
	}
	// The other business cannot read it, nor reuse its id.
	if _, err := svc.Get(ctx, qrisDev(w.b), it.ID); !sameCode(err, paymentsapi.ErrIntentNotFound) {
		t.Fatalf("other business get: %v", err)
	}
	if _, _, err := svc.Create(ctx, qrisDev(w.b), paymentsapi.CreateIntent{ID: it.ID, OrderID: order, ActorID: w.b.cashier, MethodCode: "qris", Amount: 55500}); !sameCode(err, paymentsapi.ErrIntentConflict) {
		t.Fatalf("other business same id: %v", err)
	}

	// A sale cannot use it before it is paid.
	want(t, w.push(t, w.a, w.a.cashier, qrisSale(w.a, it, 55500)), syncapi.Rejected, "qris_intent_invalid")

	// A bad signature is refused and stored nowhere (anyone can send one); a stale one too.
	note := provider.MockNotification{EventID: "ev-1", ProviderRef: it.ProviderRef, Status: provider.StatusPaid, Amount: 55500}
	h, body := signedWebhook(t, mock, note, clock.now())
	bad := h.Clone()
	bad.Set(provider.MockSignatureHeader, strings.Replace(h.Get(provider.MockSignatureHeader), "v1=", "v1=00", 1))
	if err := svc.HandleWebhook(ctx, "mock", bad, body); !sameCode(err, paymentsapi.ErrInvalidSignature) {
		t.Fatalf("bad signature: %v", err)
	}
	sh, sbody := signedWebhook(t, mock, note, clock.now().Add(-10*time.Minute))
	if err := svc.HandleWebhook(ctx, "mock", sh, sbody); !sameCode(err, paymentsapi.ErrInvalidSignature) {
		t.Fatalf("stale signature: %v", err)
	}
	if err := svc.HandleWebhook(ctx, "acme", h, body); !sameCode(err, paymentsapi.ErrProviderUnknown) {
		t.Fatalf("unknown provider: %v", err)
	}
	var invalid int
	if err := w.d.Owner.QueryRow(ctx, `select count(*) from payment_webhook_inbox where not signature_valid`).Scan(&invalid); err != nil || invalid != 0 {
		t.Fatalf("a bad signature must leave no row: %d %v", invalid, err)
	}
	if got, _ := svc.Get(ctx, qrisDev(w.a), it.ID); got.Status != "pending" {
		t.Fatalf("an invalid notification changed the intent: %s", got.Status)
	}

	// The valid one, twice: one capture.
	for range 2 {
		if err := svc.HandleWebhook(ctx, "mock", h, body); err != nil {
			t.Fatalf("webhook: %v", err)
		}
	}
	got, err := svc.Get(ctx, qrisDev(w.a), it.ID)
	if err != nil || got.Status != "captured" || got.CapturedAmount == nil || *got.CapturedAmount != 55500 || got.LateCapture {
		t.Fatalf("captured: %+v %v", got, err)
	}
	var inbox int
	if err := w.d.Owner.QueryRow(ctx, `select count(*) from payment_webhook_inbox where provider_event_id = 'ev-1' and processed_at is not null and business_id = $1 and intent_id = $2`,
		w.a.biz, it.ID).Scan(&inbox); err != nil || inbox != 1 {
		t.Fatalf("inbox rows %d %v", inbox, err)
	}
	sawCaptured := false
	for !sawCaptured {
		wctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		n, err := conn.Conn().WaitForNotification(wctx)
		cancel()
		if err != nil {
			t.Fatalf("no payment_intent.status signal: %v", err)
		}
		var ev stream.Event
		_ = json.Unmarshal([]byte(n.Payload), &ev)
		if ev.Type == stream.TypePaymentIntentStatus && strings.Contains(string(ev.Data), it.ID.String()) && strings.Contains(string(ev.Data), `"captured"`) {
			if ev.DeviceID == nil || *ev.DeviceID != w.a.device || ev.BusinessID != w.a.biz {
				t.Fatalf("signal addressed to %+v", ev)
			}
			sawCaptured = true
		}
	}

	// Wrong amount and a missing intent_id are refused; the right one is applied once.
	want(t, w.push(t, w.a, w.a.cashier, qrisSale(w.a, it, 50000)), syncapi.Rejected, "qris_intent_invalid")
	noIntent := qrisSale(w.a, it, 55500)
	delete(noIntent.payments[0], "intent_id")
	want(t, w.push(t, w.a, w.a.cashier, noIntent), syncapi.Rejected, "qris_intent_invalid")
	want(t, w.push(t, w.b, w.b.cashier, qrisSale(w.b, it, 55500)), syncapi.Rejected, "qris_intent_invalid") // another business's intent

	// An intent pays only the order it was made for.
	elsewhere := it
	elsewhere.OrderID = uuid.New()
	want(t, w.push(t, w.a, w.a.cashier, qrisSale(w.a, elsewhere, 55500)), syncapi.Rejected, "qris_intent_invalid")

	s := qrisSale(w.a, it, 55500)
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.Applied, "")
	var intentID uuid.UUID
	var providerCode, ref string
	if err := w.d.Owner.QueryRow(ctx, `select intent_id, provider_code, reference from payments where id = $1`, s.payments[0]["id"]).Scan(&intentID, &providerCode, &ref); err != nil ||
		intentID != it.ID || providerCode != "mock" || ref != it.ProviderRef {
		t.Fatalf("payment row: %v %s %s %v", intentID, providerCode, ref, err)
	}
	if got, _ := svc.Get(ctx, qrisDev(w.a), it.ID); got.PaymentID == nil || *got.PaymentID != s.payments[0]["id"].(uuid.UUID) {
		t.Fatalf("intent not marked used: %+v", got)
	}
	// The same intent for another sale: used.
	want(t, w.push(t, w.a, w.a.cashier, qrisSale(w.a, it, 55500)), syncapi.Rejected, "qris_intent_used")
	// Not an orphan: a sale uses it.
	clock.add(time.Hour)
	if list, err := svc.Orphans(ctx, w.a.biz, nil, false); err != nil || len(list) != 0 {
		t.Fatalf("orphans: %v %v", list, err)
	}

	// Expiry: past its lifetime a pending intent reads as expired; cancel leaves it so.
	ex := newIntent(t, svc, w.a, uuid.New(), 10000)
	clock.add(16 * time.Minute)
	if got, err := svc.Get(ctx, qrisDev(w.a), ex.ID); err != nil || got.Status != "expired" || got.ClosedAt == nil {
		t.Fatalf("expired: %+v %v", got, err)
	}
	if got, err := svc.Cancel(ctx, qrisDev(w.a), ex.ID); err != nil || got.Status != "expired" {
		t.Fatalf("cancel expired: %+v %v", got, err)
	}
}

func TestQRISWebhookResolvesTheBusinessFromTheIntent(t *testing.T) {
	w, svc, mock, clock := newQRIS(t)
	ctx := context.Background()
	enableQRIS(t, w, w.a)
	enableQRIS(t, w, w.b)
	a := newIntent(t, svc, w.a, uuid.New(), 55500)
	b := newIntent(t, svc, w.b, uuid.New(), 55500)

	// The lookup policy shows exactly the intent of the named charge, read only.
	err := tenant.New(w.d.App).LookupTx(ctx, tenant.Lookup{PaymentProvider: "mock", PaymentProviderRef: a.ProviderRef}, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		var biz uuid.UUID
		if err := tx.QueryRow(ctx, `select count(*), min(business_id::text)::uuid from payment_intents`).Scan(&n, &biz); err != nil {
			return err
		}
		if n != 1 || biz != w.a.biz {
			t.Errorf("lookup sees %d rows of %s", n, biz)
		}
		if tag, err := tx.Exec(ctx, `update payment_intents set qr_payload = 'x'`); err != nil || tag.RowsAffected() != 0 {
			t.Errorf("lookup may not write: %v %v", tag, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// A body cannot pick a business: whatever else it says, only the referenced intent moves.
	raw := map[string]any{"event_id": "ev-x", "provider_ref": a.ProviderRef, "status": "paid", "amount": 55500, "business_id": w.b.biz}
	body, _ := json.Marshal(raw)
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, mock.Sign(body, clock.now()))
	if err := svc.HandleWebhook(ctx, "mock", h, body); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Get(ctx, qrisDev(w.a), a.ID); got.Status != "captured" {
		t.Fatalf("a: %s", got.Status)
	}
	if got, _ := svc.Get(ctx, qrisDev(w.b), b.ID); got.Status != "pending" {
		t.Fatalf("b moved: %s", got.Status)
	}
	// An unknown charge may be a notification that beat our record of the charge: 503, the inbox row
	// stays unprocessed, and the provider's retry of the same event is applied once the charge is known.
	late := uuid.Must(uuid.NewV7())
	if _, err := w.d.Owner.Exec(ctx, `insert into payment_intents (id, business_id, outlet_id, device_id, order_id, method_code, provider_code, amount, status, expires_at, created_by)
		values ($1, $2, $3, $4, $5, 'qris', 'mock', 777, 'pending', now() + interval '1 hour', $6)`, late, w.a.biz, w.a.outlet, w.a.device, uuid.New(), w.a.cashier); err != nil {
		t.Fatal(err)
	}
	h2, body2 := signedWebhook(t, mock, provider.MockNotification{EventID: "ev-y", ProviderRef: "MOCK-race", Status: provider.StatusPaid, Amount: 777}, clock.now())
	if err := svc.HandleWebhook(ctx, "mock", h2, body2); !sameCode(err, paymentsapi.ErrProviderUnavailable) {
		t.Fatalf("unknown charge: %v", err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from payment_webhook_inbox where provider_event_id = 'ev-y' and processed_at is null`); n != 1 {
		t.Fatalf("unknown charge must stay unprocessed: %d", n)
	}
	if _, err := w.d.Owner.Exec(ctx, `update payment_intents set provider_ref = 'MOCK-race' where id = $1`, late); err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleWebhook(ctx, "mock", h2, body2); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if got, _ := svc.Get(ctx, qrisDev(w.a), late); got.Status != "captured" {
		t.Fatalf("retried event not applied: %s", got.Status)
	}
}

func TestOrphanPayments(t *testing.T) {
	w, svc, _, clock := newQRIS(t)
	ctx := context.Background()
	enableQRIS(t, w, w.a)
	enableQRIS(t, w, w.b)
	by := paymentsapi.Actor{MembershipID: uuid.NullUUID{UUID: w.a.cashier, Valid: true}}

	// Paid after cancel: an orphan at once, announced.
	late := newIntent(t, svc, w.a, uuid.New(), 30000)
	if got, err := svc.Cancel(ctx, qrisDev(w.a), late.ID); err != nil || got.Status != "cancelled" {
		t.Fatalf("cancel: %+v %v", got, err)
	}
	if got, err := svc.Simulate(ctx, w.a.biz, late.ID, "paid", nil); err != nil || got.Status != "captured" || !got.LateCapture {
		t.Fatalf("late paid: %+v %v", got, err)
	}
	// Paid with another amount: an orphan at once. Paid right and unused: not yet.
	odd := newIntent(t, svc, w.a, uuid.New(), 20000)
	amt := int64(19000)
	if _, err := svc.Simulate(ctx, w.a.biz, odd.ID, "paid", &amt); err != nil {
		t.Fatal(err)
	}
	idle := newIntent(t, svc, w.a, uuid.New(), 15000)
	if _, err := svc.Simulate(ctx, w.a.biz, idle.ID, "paid", nil); err != nil {
		t.Fatal(err)
	}
	reasons := func(biz uuid.UUID) map[uuid.UUID]string {
		t.Helper()
		list, err := svc.Orphans(ctx, biz, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		out := map[uuid.UUID]string{}
		for _, o := range list {
			out[o.Intent.ID] = o.Reason
		}
		return out
	}
	if r := reasons(w.a.biz); len(r) != 2 || r[late.ID] != "paid_after_close" || r[odd.ID] != "amount_mismatch" {
		t.Fatalf("orphans now: %v", r)
	}
	if n := w.count(t, w.a.biz, `select count(*) from outbox_events where type = 'payment.orphaned'`); n != 2 {
		t.Fatalf("payment.orphaned events: %d", n)
	}
	if r := reasons(w.b.biz); len(r) != 0 {
		t.Fatalf("other business sees %v", r)
	}
	clock.add(31 * time.Minute)
	if r := reasons(w.a.biz); len(r) != 3 || r[idle.ID] != "not_attached" {
		t.Fatalf("after grace: %v", r)
	}
	// Restricted scope: a member of another outlet only.
	if list, err := svc.Orphans(ctx, w.a.biz, []uuid.UUID{w.a.otherOutlet}, false); err != nil || len(list) != 0 {
		t.Fatalf("scoped: %v %v", list, err)
	}

	// Link the late money to a sale that was paid short.
	s := w.a.sale()
	s.payments[0]["amount"], s.payments[0]["tendered"], s.payments[0]["change_due"] = 25500, 25500, 0
	want(t, w.push(t, w.a, w.a.cashier, s), syncapi.NeedsReview, "payment_short")
	if _, err := svc.Link(ctx, w.a.biz, late.ID, s.id(), "", auth.ScopeOf([]uuid.UUID{w.a.otherOutlet}), by); !sameCode(err, auth.ErrOutletOutOfScope) {
		t.Fatalf("out of scope: %v", err)
	}
	if _, err := svc.Link(ctx, w.a.biz, late.ID, uuid.New(), "", auth.ScopeAll(), by); !sameCode(err, paymentsapi.ErrOrderNotFound) {
		t.Fatalf("unknown order: %v", err)
	}
	over := w.a.sale()
	over.payments[0]["amount"], over.payments[0]["tendered"], over.payments[0]["change_due"] = 50000, 50000, 0
	want(t, w.push(t, w.a, w.a.cashier, over), syncapi.NeedsReview, "payment_short")
	if _, err := svc.Link(ctx, w.a.biz, late.ID, over.id(), "", auth.ScopeAll(), by); !sameCode(err, paymentsapi.ErrOrderOverpaid) {
		t.Fatalf("overpay: %v", err)
	}
	o, err := svc.Link(ctx, w.a.biz, late.ID, s.id(), "pelanggan bayar ulang", auth.ScopeAll(), by)
	if err != nil || o.Resolution == nil || o.Resolution.Action != "linked" || o.Resolution.PaymentID == nil {
		t.Fatalf("link: %+v %v", o, err)
	}
	var paid int64
	if err := w.d.Owner.QueryRow(ctx, `select paid_total from orders where id = $1`, s.id()).Scan(&paid); err != nil || paid != 55500 {
		t.Fatalf("paid_total %d %v", paid, err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from payments where intent_id = $1 and order_id = $2 and amount = 30000 and method_code = 'qris'`, late.ID, s.id()); n != 1 {
		t.Fatalf("linked payment rows %d", n)
	}
	if _, err := svc.Link(ctx, w.a.biz, late.ID, s.id(), "", auth.ScopeAll(), by); !sameCode(err, paymentsapi.ErrOrphanResolved) {
		t.Fatalf("link twice: %v", err)
	}
	// A device cannot use the linked money any more.
	want(t, w.push(t, w.a, w.a.cashier, qrisSale(w.a, late, 30000)), syncapi.Rejected, "qris_intent_used")

	// Refunded outside: a note is required; the money is not recorded.
	if _, err := svc.RefundedOutside(ctx, w.a.biz, odd.ID, " ", auth.ScopeAll(), by); err == nil {
		t.Fatal("refund without note")
	}
	if o, err := svc.RefundedOutside(ctx, w.a.biz, odd.ID, "transfer balik BCA 123", auth.ScopeAll(), by); err != nil || o.Resolution.Action != "refunded_outside" {
		t.Fatalf("refunded outside: %+v %v", o, err)
	}
	want(t, w.push(t, w.a, w.a.cashier, qrisSale(w.a, odd, 19000)), syncapi.Rejected, "qris_intent_used")
	if r := reasons(w.a.biz); len(r) != 1 || r[idle.ID] == "" {
		t.Fatalf("left: %v", r)
	}
	if list, err := svc.Orphans(ctx, w.a.biz, nil, true); err != nil || len(list) != 2 {
		t.Fatalf("resolved: %v %v", list, err)
	}
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where action in ('payment.orphan_linked', 'payment.orphan_refunded_outside')`); n != 2 {
		t.Fatalf("audit %d", n)
	}
	// The other business cannot settle it.
	if _, err := svc.RefundedOutside(ctx, w.b.biz, idle.ID, "x", auth.ScopeAll(), paymentsapi.Actor{MembershipID: uuid.NullUUID{UUID: w.b.cashier, Valid: true}}); !sameCode(err, paymentsapi.ErrOrphanNotFound) {
		t.Fatalf("cross business: %v", err)
	}
	// Resolutions are append only.
	ctxB := context.Background()
	tx, err := w.d.App.Begin(ctxB)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctxB) //nolint:errcheck
	if _, err := tx.Exec(ctxB, "select set_config('app.business_id', $1, true)", w.a.biz.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctxB, `delete from payment_orphan_resolutions`); err == nil {
		t.Fatal("a resolution was deleted")
	}
}
