//go:build integration

package main

// CORE-38 / payments.md section 5: the QRIS part of a refund the cashier recorded is asked of Piti afterwards.
// The refund itself is the sales mutation and never waits for Piti (ADR-0007: refund rows are append-only);
// payment_provider_refunds is the server's queue and ledger of the provider side.

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	paymentsapi "pos/api/internal/core/payments/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

type pitiRefundWorld struct {
	c *cashWorld
	*pitiWorld
	order uuid.UUID
	sale  *sale
	pay   string // Piti's id of the charge
}

// newPitiRefundWorld sells Rp55.500 paid entirely by QRIS through the platform Piti account of business A.
func newPitiRefundWorld(t *testing.T) *pitiRefundWorld {
	t.Helper()
	c := newCashWorld(t)
	p := newPitiWorldOn(t, c.salesWorld)
	m := p.registerPlatform(t, p.a, "Warung A")
	if err := p.route(t, p.a, "piti"); err != nil {
		t.Fatal(err)
	}
	order := uuid.New()
	it, _, err := p.svc.Create(context.Background(), qrisDev(p.a), paymentsapi.CreateIntent{ID: uuid.Must(uuid.NewV7()), OrderID: order,
		ActorID: p.a.cashier, MethodCode: "qris", Amount: 55500})
	if err != nil {
		t.Fatal(err)
	}
	p.fake.Pay(it.ProviderRef)
	h, body := pitiEvent(t, p.platform, "evt_sale", "payment.paid", it.ProviderRef, m.MerchantRef, 55500)
	if err := p.svc.HandleWebhook(context.Background(), "piti", h, body); err != nil {
		t.Fatal(err)
	}
	s := qrisSale(p.a, it, 55500)
	want(t, c.push(t, c.a, c.cashier, s), syncapi.Applied, "")
	return &pitiRefundWorld{c: c, pitiWorld: p, order: s.id(), sale: s, pay: it.ProviderRef}
}

func (w *pitiRefundWorld) refund(t *testing.T, body map[string]any) syncapi.Result {
	t.Helper()
	return w.c.send(t, "refund.create", w.c.cashier, w.c.supervisor, body)
}

// work delivers refund.created to the core subscription, then runs the job once.
func (w *pitiRefundWorld) work(t *testing.T) int {
	t.Helper()
	bus := events.NewBus()
	if err := bus.Subscribe(w.svc.RefundSubscription()); err != nil {
		t.Fatal(err)
	}
	d := events.NewDispatcher(tenant.New(w.d.App), bus, func(context.Context, pgx.Tx) (map[string]bool, error) { return map[string]bool{}, nil }, events.Config{MaxBusiness: 100000, MaxPages: 100})
	// The dispatcher takes an event only once no older transaction is open anywhere (see settle): loop until it did.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, err := d.Dispatch(context.Background()); err != nil {
			t.Fatal(err)
		}
		if w.count(t, w.a.biz, `select count(*) from outbox_events where type = 'refund.created' and published_at is null`) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("refund.created was not delivered in 20s")
		}
	}
	n, err := w.svc.RunRefundWorker(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

type provRefund struct {
	id     uuid.UUID
	amount int64
	status string
	ref    string
	tries  int
}

func (w *pitiRefundWorld) rows(t *testing.T) []provRefund {
	t.Helper()
	res, err := w.svc.ProviderRefunds(context.Background(), w.a.biz, "")
	if err != nil {
		t.Fatal(err)
	}
	list := res.Data
	var out []provRefund
	for i := len(list) - 1; i >= 0; i-- { // oldest first
		x := list[i]
		out = append(out, provRefund{x.ID, x.Amount, x.Status, x.ProviderRefundRef, x.Attempts})
	}
	return out
}

func (w *pitiRefundWorld) refundPosts() []string {
	var keys []string
	for _, c := range w.fake.Calls() {
		if c.Method == http.MethodPost && strings.HasSuffix(c.Path, "/refunds") {
			keys = append(keys, c.IdempotencyKey)
		}
	}
	return keys
}

func TestPitiRefundFullIsAskedOnceAndReplaysAreIdempotent(t *testing.T) {
	w := newPitiRefundWorld(t)
	coffee, tea := w.sale.lines[0]["id"].(uuid.UUID), w.sale.lines[1]["id"].(uuid.UUID)
	body := refundBody(w.order, uuid.Nil, "returned", 55500, []map[string]any{rline(coffee, "2"), rline(tea, "1")}, rpay("qris", 55500))
	want(t, w.refund(t, body), syncapi.Applied, "")
	// The sale side is done before the provider is asked: refund rows exist, none was changed by the provider side.
	if n := w.count(t, w.a.biz, `select count(*) from refund_payments where method_code = 'qris' and amount = 55500`); n != 1 {
		t.Fatalf("refund_payments rows = %d", n)
	}
	if got := w.rows(t); len(got) != 0 {
		t.Fatalf("nothing is asked before the job runs: %+v", got)
	}
	if w.work(t) != 1 {
		t.Fatal("one provider refund was due")
	}
	got := w.rows(t)
	if len(got) != 1 || got[0].amount != 55500 || got[0].status != "succeeded" || !strings.HasPrefix(got[0].ref, "rf_") {
		t.Fatalf("provider refund: %+v", got)
	}
	if res, _ := w.svc.ProviderRefunds(context.Background(), w.a.biz, ""); len(res.Data) != 1 || res.Data[0].OrderID != w.order || res.Data[0].OrderNumber == "" {
		t.Fatalf("the list names the order of the refund: %+v", res.Data)
	}
	keys := w.refundPosts()
	if len(keys) != 1 || keys[0] != got[0].id.String() {
		t.Fatalf("one POST keyed by the row id, got %v", keys)
	}
	// Replays: the same mutation again, the job again, the dispatcher again: still one ask.
	want(t, w.refund(t, body), syncapi.Applied, "")
	w.work(t)
	w.work(t)
	if len(w.rows(t)) != 1 || len(w.refundPosts()) != 1 {
		t.Fatalf("replay asked again: rows %d posts %d", len(w.rows(t)), len(w.refundPosts()))
	}
	if n := w.count(t, w.a.biz, `select count(*) from refunds`); n != 1 {
		t.Fatalf("refunds = %d", n)
	}
	// Business B sees none of it.
	if other, err := w.svc.ProviderRefunds(context.Background(), w.b.biz, ""); err != nil || len(other.Data) != 0 {
		t.Fatalf("B sees %d provider refunds: %v", len(other.Data), err)
	}
}

func TestPitiRefundPartialThenRestAndPendingUntilPitiCompletes(t *testing.T) {
	w := newPitiRefundWorld(t)
	w.fake.PendingRefunds = true // a live Piti refund is processed by hand
	coffee, tea := w.sale.lines[0]["id"].(uuid.UUID), w.sale.lines[1]["id"].(uuid.UUID)
	want(t, w.refund(t, refundBody(w.order, uuid.Nil, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("qris", 16650))), syncapi.Applied, "")
	w.work(t)
	want(t, w.refund(t, refundBody(w.order, uuid.Nil, "returned", 38850, []map[string]any{rline(coffee, "1"), rline(tea, "1")}, rpay("qris", 38850))), syncapi.Applied, "")
	w.work(t)
	got := w.rows(t)
	if len(got) != 2 || got[0].amount != 16650 || got[1].amount != 38850 || got[0].status != "pending" || got[1].status != "pending" || got[0].ref == "" {
		t.Fatalf("two pending provider refunds: %+v", got)
	}
	if keys := w.refundPosts(); len(keys) != 2 || keys[0] == keys[1] {
		t.Fatalf("each refund has its own idempotency key: %v", keys)
	}
	// Not asked again while it waits.
	w.work(t)
	if len(w.refundPosts()) != 2 {
		t.Fatal("a pending refund must be polled, not asked again")
	}
	// Piti sends the money; the next poll says so.
	w.fake.CompleteRefunds()
	w.clock.add(30 * time.Minute)
	if w.work(t) != 2 {
		t.Fatal("both pending refunds were due for a poll")
	}
	for _, r := range w.rows(t) {
		if r.status != "succeeded" {
			t.Fatalf("after completion: %+v", w.rows(t))
		}
	}
	if len(w.refundPosts()) != 2 {
		t.Fatal("polling must not create refunds")
	}
}

func TestPitiRefundProviderFailureNeverBlocksTheRefund(t *testing.T) {
	w := newPitiRefundWorld(t)
	coffee, tea := w.sale.lines[0]["id"].(uuid.UUID), w.sale.lines[1]["id"].(uuid.UUID)
	down := true
	status := http.StatusInternalServerError
	w.fake.Hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if down && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/refunds") {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(status)
			_, _ = rw.Write([]byte(`{"error":{"code":"server_error","message":"boom"}}`))
			return true
		}
		return false
	}
	body := refundBody(w.order, uuid.Nil, "returned", 55500, []map[string]any{rline(coffee, "2"), rline(tea, "1")}, rpay("qris", 55500))
	want(t, w.refund(t, body), syncapi.Applied, "")
	if n := w.count(t, w.a.biz, `select count(*) from orders where id = $1 and status = 'refunded'`, w.order); n != 1 {
		t.Fatal("the order is refunded whatever the provider says")
	}

	// Piti is down (500, outcome unknown): the ask is retried later with the same key.
	w.work(t)
	got := w.rows(t)
	if len(got) != 1 || got[0].status != "queued" || got[0].tries != 1 {
		t.Fatalf("after a transient failure: %+v", got)
	}
	if w.work(t) != 0 {
		t.Fatal("a failed ask waits for its backoff")
	}
	down = false
	w.clock.add(5 * time.Minute)
	w.work(t)
	if got = w.rows(t); got[0].status != "succeeded" || got[0].tries != 2 {
		t.Fatalf("after Piti is back: %+v", got)
	}
	keys := w.refundPosts()
	if len(keys) != 2 || keys[0] != keys[1] || keys[0] != got[0].id.String() {
		t.Fatalf("the retry carries the same Idempotency-Key: %v", keys)
	}
}

func TestPitiRefundRejectedByPitiIsFlaggedForTheOwner(t *testing.T) {
	w := newPitiRefundWorld(t)
	coffee := w.sale.lines[0]["id"].(uuid.UUID)
	w.fake.Hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/refunds") {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = rw.Write([]byte(`{"error":{"code":"refund_exceeds_payment","message":"Melebihi pembayaran"}}`))
			return true
		}
		return false
	}
	want(t, w.refund(t, refundBody(w.order, uuid.Nil, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("qris", 16650))), syncapi.Applied, "")
	w.work(t)
	got := w.rows(t)
	if len(got) != 1 || got[0].status != "needs_attention" {
		t.Fatalf("a definite rejection needs the owner: %+v", got)
	}
	if n := w.count(t, w.a.biz, `select count(*) from audit_log where action = 'payment.provider_refund_attention'`); n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
	if res, _ := w.svc.ProviderRefunds(context.Background(), w.a.biz, "needs_attention"); len(res.Data) != 1 || res.Data[0].LastError == "" || res.NeedsAttention != 1 {
		t.Fatalf("the owner's list: %+v", res)
	}
	// It is not asked again, and the cashier's refund stands.
	w.clock.add(48 * time.Hour)
	if w.work(t) != 0 {
		t.Fatal("needs_attention is not retried")
	}
	if n := w.count(t, w.a.biz, `select count(*) from refunds`); n != 1 {
		t.Fatalf("refunds = %d", n)
	}
	// The money still owed is not double-counted: a later refund of the rest can still be asked.
	tea := w.sale.lines[1]["id"].(uuid.UUID)
	w.fake.Hook = nil
	want(t, w.refund(t, refundBody(w.order, uuid.Nil, "returned", 38850, []map[string]any{rline(coffee, "1"), rline(tea, "1")}, rpay("qris", 38850))), syncapi.Applied, "")
	w.work(t)
	if got = w.rows(t); len(got) != 2 || got[1].status != "succeeded" || got[1].amount != 38850 {
		t.Fatalf("second refund: %+v", got)
	}
}

func TestPitiRefundCashPartOfAnOrderIsNotAskedOfTheProvider(t *testing.T) {
	w := newPitiRefundWorld(t)
	coffee := w.sale.lines[0]["id"].(uuid.UUID)
	shift := w.c.open(t, w.c.cashier, 50000)
	// The customer paid by QRIS but the cashier hands the refund back in cash (CORE-24 rule 3): no provider refund.
	want(t, w.refund(t, refundBody(w.order, shift, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("cash", 16650))), syncapi.Applied, "")
	w.work(t)
	if len(w.rows(t)) != 0 || len(w.refundPosts()) != 0 {
		t.Fatal("a cash refund must not touch the provider")
	}
}

// A lack of balance, a rate limit and an outage are Piti's state, not the order's: they are retried by themselves with the
// same key until a week has passed (CORE-38 review 1, 2).
func TestPitiRefundInsufficientBalanceIsRetriedUntilItWorks(t *testing.T) {
	w := newPitiRefundWorld(t)
	coffee := w.sale.lines[0]["id"].(uuid.UUID)
	lacking := true
	w.fake.Hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if lacking && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/refunds") {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = rw.Write([]byte(`{"error":{"code":"insufficient_balance","message":"Saldo belum cukup"}}`))
			return true
		}
		return false
	}
	want(t, w.refund(t, refundBody(w.order, uuid.Nil, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("qris", 16650))), syncapi.Applied, "")
	w.work(t)
	if got := w.rows(t); len(got) != 1 || got[0].status != "queued" {
		t.Fatalf("insufficient balance waits: %+v", got)
	}
	w.clock.add(2 * time.Hour)
	w.work(t)
	if got := w.rows(t); got[0].status != "queued" || got[0].tries < 2 {
		t.Fatalf("still waiting: %+v", got)
	}
	lacking = false // the next settlement came in
	w.clock.add(24 * time.Hour)
	w.work(t)
	got := w.rows(t)
	if got[0].status != "succeeded" {
		t.Fatalf("after the balance is there: %+v", got)
	}
	keys := w.refundPosts()
	for _, k := range keys {
		if k != got[0].id.String() {
			t.Fatalf("every retry uses the same key: %v", keys)
		}
	}
	// A week without success flags it for the owner.
	w2 := newPitiRefundWorld(t)
	w2.fake.Hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/refunds") {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = rw.Write([]byte(`{"error":{"code":"insufficient_balance","message":"Saldo belum cukup"}}`))
			return true
		}
		return false
	}
	want(t, w2.refund(t, refundBody(w2.order, uuid.Nil, "returned", 16650, []map[string]any{rline(w2.sale.lines[0]["id"].(uuid.UUID), "1")}, rpay("qris", 16650))), syncapi.Applied, "")
	w2.work(t)
	w2.clock.add(8 * 24 * time.Hour)
	w2.work(t)
	if got := w2.rows(t); got[0].status != "needs_attention" {
		t.Fatalf("after a week: %+v", got)
	}
}

// The owner retries a refund Piti refused for good: a new attempt, with a new Idempotency-Key (the old key would replay
// the refusal), and the old row stays as it was (ADR-0007).
func TestPitiRefundManualRetryUsesANewKey(t *testing.T) {
	w := newPitiRefundWorld(t)
	coffee := w.sale.lines[0]["id"].(uuid.UUID)
	refuse := true
	w.fake.Hook = func(rw http.ResponseWriter, r *http.Request) bool {
		if refuse && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/refunds") {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = rw.Write([]byte(`{"error":{"code":"refund_exceeds_payment","message":"Melebihi pembayaran"}}`))
			return true
		}
		return false
	}
	want(t, w.refund(t, refundBody(w.order, uuid.Nil, "returned", 16650, []map[string]any{rline(coffee, "1")}, rpay("qris", 16650))), syncapi.Applied, "")
	w.work(t)
	first := w.rows(t)
	if len(first) != 1 || first[0].status != "needs_attention" {
		t.Fatalf("setup: %+v", first)
	}
	if _, err := w.svc.RetryProviderRefund(context.Background(), w.b.biz, first[0].id, w.actor(w.b)); !sameCode(err, paymentsapi.ErrProviderRefundNotFound) {
		t.Fatalf("B retries A's refund: %v", err)
	}
	refuse = false
	if _, err := w.svc.RetryProviderRefund(context.Background(), w.a.biz, first[0].id, w.actor(w.a)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.RetryProviderRefund(context.Background(), w.a.biz, first[0].id, w.actor(w.a)); !sameCode(err, paymentsapi.ErrProviderRefundState) {
		t.Fatalf("a second retry of the same row: %v", err)
	}
	w.work(t)
	res, _ := w.svc.ProviderRefunds(context.Background(), w.a.biz, "")
	if len(res.Data) != 2 || res.NeedsAttention != 0 {
		t.Fatalf("rows after retry: %+v", res)
	}
	var old, fresh *paymentsapi.ProviderRefund
	for i := range res.Data {
		if res.Data[i].ID == first[0].id {
			old = &res.Data[i]
		} else {
			fresh = &res.Data[i]
		}
	}
	if old == nil || fresh == nil || old.Status != "retried" || fresh.Status != "succeeded" || fresh.Attempt != 2 {
		t.Fatalf("old %+v fresh %+v", old, fresh)
	}
	keys := w.refundPosts()
	if len(keys) != 2 || keys[0] == keys[1] || keys[1] != fresh.ID.String() {
		t.Fatalf("the new attempt has its own key: %v", keys)
	}
}
