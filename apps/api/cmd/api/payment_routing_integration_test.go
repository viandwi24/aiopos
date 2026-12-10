//go:build integration

package main

// PKG-03: routing of QRIS to a primary and a fallback provider, the second (mock2) provider, and the rules
// that keep a fallback from making a second payable charge. Real Postgres as pos_app.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/payments"
	paymentsapi "pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/platform/tenant"
)

const mock2Secret = "test-mock2-webhook-secret-0123456789"

// stubProv is a provider whose charge can be made to fail, and that counts what it was asked. It does
// not implement provider.RefDeriver: stubDeriver adds it.
type stubProv struct {
	code      string
	mu        sync.Mutex
	creates   int
	cancels   int
	cancelRef string
	createErr error
	cancelErr error
	tomb      bool          // promises the cancel tombstone (Capabilities.CancelTombstone)
	block     chan struct{} // when set, CreateCharge waits for it to close
	entered   chan struct{} // receives once when CreateCharge starts
}

func (s *stubProv) Code() string { return s.code }
func (s *stubProv) Capabilities() provider.Capabilities {
	return provider.Capabilities{QRISDynamic: true, Cancel: true, CancelTombstone: s.tomb}
}

func (s *stubProv) CreateCharge(_ context.Context, req provider.ChargeRequest) (provider.Charge, error) {
	if s.entered != nil {
		select {
		case s.entered <- struct{}{}:
		default:
		}
	}
	if s.block != nil {
		<-s.block
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.creates++
	if s.createErr != nil {
		return provider.Charge{}, s.createErr
	}
	ref := strings.ToUpper(s.code) + "-" + req.IntentID.String()
	return provider.Charge{ProviderRef: ref, QRPayload: "STUB|" + ref}, nil
}

func (s *stubProv) QueryStatus(context.Context, string) (provider.Status, error) {
	return provider.StatusPending, nil
}

func (s *stubProv) CancelCharge(_ context.Context, ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancels++
	s.cancelRef = ref
	return s.cancelErr
}

func (s *stubProv) ParseWebhook(http.Header, []byte) (provider.WebhookEvent, error) {
	return provider.WebhookEvent{}, provider.ErrSignature
}

func (s *stubProv) reset(createErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.creates, s.cancels, s.cancelRef, s.createErr, s.cancelErr = 0, 0, "", createErr, nil
}

func (s *stubProv) calls() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creates, s.cancels
}

type stubDeriver struct{ *stubProv }

func (d stubDeriver) ChargeRef(id uuid.UUID) string {
	return strings.ToUpper(d.code) + "-" + id.String()
}

type routingWorld struct {
	*salesWorld
	svc    *payments.IntentService
	mock   provider.Mock
	mock2  provider.Mock2
	clock  *qrisClock
	plain  *stubProv // no RefDeriver
	deriv  *stubProv // with RefDeriver and the cancel tombstone
	notomb *stubProv // with RefDeriver, but its cancel promises no tombstone
	by     paymentsapi.Actor
	byOpts paymentsapi.Actor
}

func newRouting(t *testing.T) *routingWorld {
	t.Helper()
	w := newSalesWorld(t)
	clock := &qrisClock{}
	run := tenant.New(w.d.App)
	mock := provider.Mock{Secret: []byte(qrisSecret), Now: clock.now, Ledger: payments.InboxLedger(run, provider.MockCode), Tombs: &provider.Tombstones{}}
	mock2 := provider.Mock2{Secret: []byte(mock2Secret), Now: clock.now, Ledger: payments.InboxLedger(run, provider.Mock2Code), Tombs: &provider.Tombstones{}}
	plain, deriv, notomb := &stubProv{code: "plain"}, &stubProv{code: "deriv", tomb: true}, &stubProv{code: "notomb"}
	svc := payments.NewIntents(run, payments.IntentOptions{Provider: mock, Providers: []provider.Provider{mock2, plain, stubDeriver{deriv}, stubDeriver{notomb}},
		Simulator: true, Now: clock.now})
	enableQRIS(t, w, w.a)
	enableQRIS(t, w, w.b)
	return &routingWorld{salesWorld: w, svc: svc, mock: mock, mock2: mock2, clock: clock, plain: plain, deriv: deriv, notomb: notomb,
		by: paymentsapi.Actor{MembershipID: uuid.NullUUID{UUID: w.a.cashier, Valid: true}}}
}

func (r *routingWorld) route(t *testing.T, sh tenantShop, primary, fallback, on string) {
	t.Helper()
	if _, err := r.svc.SetRoute(context.Background(), sh.biz, "qris", paymentsapi.RouteSet{Primary: primary, Fallback: fallback, FallbackOn: on},
		paymentsapi.Actor{MembershipID: uuid.NullUUID{UUID: sh.cashier, Valid: true}}); err != nil {
		t.Fatalf("set route %s/%s: %v", primary, fallback, err)
	}
}

func (r *routingWorld) create(sh tenantShop, amount int64) (paymentsapi.Intent, error) {
	it, _, err := r.svc.Create(context.Background(), qrisDev(sh), paymentsapi.CreateIntent{
		ID: uuid.Must(uuid.NewV7()), OrderID: uuid.New(), ActorID: sh.cashier, MethodCode: "qris", Amount: amount})
	return it, err
}

func (r *routingWorld) attempts(t *testing.T, sh tenantShop, id uuid.UUID) []string {
	t.Helper()
	list, err := r.svc.Attempts(context.Background(), sh.biz, id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range list {
		out = append(out, a.ProviderCode+":"+a.Outcome)
	}
	return out
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("attempts = %v, want %v", got, want)
	}
}

func TestPaymentRoutingPerBusinessAndSecondProvider(t *testing.T) {
	r := newRouting(t)
	ctx := context.Background()

	// No route: the server default serves, and the screen says so.
	v, err := r.svc.Routes(ctx, r.a.biz)
	if err != nil || v.DefaultProvider != "mock" || len(v.Routes) != 1 || v.Routes[0].Effective != "mock" || v.Routes[0].Primary != "" {
		t.Fatalf("routes: %+v %v", v, err)
	}
	if it, err := r.create(r.a, 10000); err != nil || it.ProviderCode != "mock" {
		t.Fatalf("default route: %+v %v", it, err)
	}

	// Business A routes to mock2; B keeps the default.
	r.route(t, r.a, "mock2", "", "")
	itA, err := r.create(r.a, 12000)
	if err != nil || itA.ProviderCode != "mock2" || !strings.HasPrefix(itA.QRPayload, "MOCK2-QRIS|") || !strings.HasPrefix(itA.ProviderRef, "M2-") {
		t.Fatalf("business A on mock2: %+v %v", itA, err)
	}
	itB, err := r.create(r.b0(), 13000)
	if err != nil || itB.ProviderCode != "mock" {
		t.Fatalf("business B on the default: %+v %v", itB, err)
	}
	if got, _ := r.svc.Routes(ctx, r.b.biz); got.Routes[0].Primary != "" || got.Routes[0].Effective != "mock" {
		t.Fatalf("B's route must be untouched: %+v", got.Routes)
	}
	if n := r.count(t, r.a.biz, `select count(*) from audit_log where action = 'payment.route_changed'`); n != 1 {
		t.Fatalf("route audit rows = %d", n)
	}

	// Validation: only registered QRIS providers, a fallback unlike the primary, and QRIS methods only.
	for name, set := range map[string]paymentsapi.RouteSet{
		"unknown primary":  {Primary: "acme"},
		"same fallback":    {Primary: "mock", Fallback: "mock"},
		"fallback alone":   {Fallback: "mock2"},
		"bad fallback_on":  {Primary: "mock", FallbackOn: "always"},
		"unknown fallback": {Primary: "mock", Fallback: "ghost"},
	} {
		if _, err := r.svc.SetRoute(ctx, r.a.biz, "qris", set, r.by); !sameCode(err, paymentsapi.ErrRouteInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := r.svc.SetRoute(ctx, r.a.biz, "cash", paymentsapi.RouteSet{Primary: "mock"}, r.by); !sameCode(err, paymentsapi.ErrMethodUnsupported) {
		t.Fatalf("cash route: %v", err)
	}

	// mock2 verifies its own signature scheme: a body signed the mock way, with the mock secret, or with
	// the wrong mock2 secret is refused; the right one is applied once.
	sim := func(secret string, at time.Time, ref string, amount int64) (http.Header, []byte) {
		h, body, err := provider.Mock2{Secret: []byte(secret)}.SimulateNotification(provider.SimulatedEvent{
			EventID: "m2-ev-" + ref, ProviderRef: ref, Status: provider.StatusPaid, Amount: amount, Fee: 300, OccurredAt: at, SignedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		return h, body
	}
	now := r.clock.now()
	h, body := sim(mock2Secret, now, itA.ProviderRef, 12000)
	mockHeader := http.Header{provider.MockSignatureHeader: []string{r.mock.Sign(body, now)}}
	for name, hdr := range map[string]http.Header{
		"signed the mock way": mockHeader,
		"no headers":          {},
		"wrong secret": func() http.Header {
			x, _ := sim("a-different-secret-0123456789", now, itA.ProviderRef, 12000)
			return x
		}(),
		"stale": func() http.Header {
			x, _ := sim(mock2Secret, now.Add(-10*time.Minute), itA.ProviderRef, 12000)
			return x
		}(),
	} {
		if err := r.svc.HandleWebhook(ctx, "mock2", hdr, body); !sameCode(err, paymentsapi.ErrInvalidSignature) {
			t.Fatalf("mock2 %s: %v", name, err)
		}
	}
	// And the mock secret cannot sign for mock2's address the other way round either.
	mh := http.Header{}
	mh.Set(provider.Mock2SignatureHeader, "v2=AAAA")
	mh.Set(provider.Mock2TimestampHeader, fmt.Sprint(now.Unix()))
	if err := r.svc.HandleWebhook(ctx, "mock", mh, body); !sameCode(err, paymentsapi.ErrInvalidSignature) {
		t.Fatalf("mock address with mock2 headers: %v", err)
	}
	for range 2 {
		if err := r.svc.HandleWebhook(ctx, "mock2", h, body); err != nil {
			t.Fatalf("mock2 webhook: %v", err)
		}
	}
	got, err := r.svc.Get(ctx, qrisDev(r.a), itA.ID)
	if err != nil || got.Status != "captured" || got.CapturedAmount == nil || *got.CapturedAmount != 12000 {
		t.Fatalf("captured through mock2: %+v %v", got, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from payment_webhook_inbox where provider_code = 'mock2' and processed_at is not null`); n != 1 {
		t.Fatalf("mock2 inbox rows = %d", n)
	}
	// An unregistered provider address is unknown.
	if err := r.svc.HandleWebhook(ctx, "acme", h, body); !sameCode(err, paymentsapi.ErrProviderUnknown) {
		t.Fatalf("unknown provider: %v", err)
	}
}

// b0 is business B's shop (named to read well in the tests above).
func (r *routingWorld) b0() tenantShop { return r.b }

func TestPaymentFallbackRules(t *testing.T) {
	r := newRouting(t)
	ctx := context.Background()
	reject := fmt.Errorf("%w: refused", provider.ErrRejected)
	timeout := context.DeadlineExceeded

	live := func(order uuid.UUID) int {
		return r.count(t, r.a.biz, `select count(*) from payment_intents where order_id = $1 and status = 'pending' and provider_ref is not null`, order)
	}

	t.Run("a sure failure moves to the fallback with the same id", func(t *testing.T) {
		r.route(t, r.a, "plain", "mock2", "failure")
		r.plain.reset(reject)
		it, err := r.create(r.a, 15000)
		if err != nil || it.ProviderCode != "mock2" || it.Status != "pending" || it.ProviderRef == "" {
			t.Fatalf("fallback: %+v %v", it, err)
		}
		eq(t, r.attempts(t, r.a, it.ID), []string{"plain:failed", "mock2:charged"})
		if c, _ := r.plain.calls(); c != 1 {
			t.Fatalf("primary asked %d times", c)
		}
		// A resend of the same request neither asks again nor makes a second charge.
		again, created, err := r.svc.Create(ctx, qrisDev(r.a), paymentsapi.CreateIntent{ID: it.ID, OrderID: it.OrderID, ActorID: r.a.cashier, MethodCode: "qris", Amount: 15000})
		if err != nil || created || again.ProviderRef != it.ProviderRef || again.ProviderCode != "mock2" {
			t.Fatalf("resend: %+v %v %v", again, created, err)
		}
		if c, _ := r.plain.calls(); c != 1 {
			t.Fatalf("primary asked again by a resend: %d", c)
		}
		if live(it.OrderID) != 1 {
			t.Fatal("exactly one live charge expected")
		}
		// Once charged, the provider is fixed: the database refuses a move.
		if _, err := r.d.Owner.Exec(ctx, `update payment_intents set provider_code = 'plain' where id = $1`, it.ID); err == nil {
			t.Fatal("a charged intent must not change provider")
		}
	})

	t.Run("an unsure outcome never uses the fallback by default", func(t *testing.T) {
		r.route(t, r.a, "deriv", "mock2", "failure")
		r.deriv.reset(timeout)
		it, err := r.create(r.a, 16000)
		if !sameCode(err, paymentsapi.ErrProviderUnavailable) || it.Status != "failed" {
			t.Fatalf("timeout: %+v %v", it, err)
		}
		eq(t, r.attempts(t, r.a, it.ID), []string{"deriv:unknown"})
		if _, cancels := r.deriv.calls(); cancels != 0 {
			t.Fatalf("no cancel is needed when no fallback follows: %d", cancels)
		}
		if live(it.OrderID) != 0 {
			t.Fatal("a failed intent must have no live charge")
		}
	})

	t.Run("failure_or_timeout needs a certain cancel", func(t *testing.T) {
		r.route(t, r.a, "deriv", "mock2", "failure_or_timeout")
		r.deriv.reset(timeout)
		it, err := r.create(r.a, 17000)
		if err != nil || it.ProviderCode != "mock2" {
			t.Fatalf("cancelled then fallback: %+v %v", it, err)
		}
		eq(t, r.attempts(t, r.a, it.ID), []string{"deriv:unknown_cancelled", "mock2:charged"})
		if _, cancels := r.deriv.calls(); cancels != 1 || r.deriv.cancelRef != "DERIV-"+it.ID.String() {
			t.Fatalf("cancel of the first charge: %d %q", cancels, r.deriv.cancelRef)
		}

		// The cancel fails: the first charge may still be payable, so there is no fallback.
		r.deriv.reset(timeout)
		r.deriv.cancelErr = errors.New("cancel refused")
		it, err = r.create(r.a, 18000)
		if !sameCode(err, paymentsapi.ErrProviderUnavailable) || it.Status != "failed" {
			t.Fatalf("cancel failed: %+v %v", it, err)
		}
		eq(t, r.attempts(t, r.a, it.ID), []string{"deriv:unknown"})

		// A provider that cannot name its charge from our id cannot be cancelled for sure either.
		if _, err := r.svc.SetRoute(ctx, r.a.biz, "qris", paymentsapi.RouteSet{Primary: "plain", Fallback: "mock2", FallbackOn: "failure_or_timeout"}, r.by); !sameCode(err, paymentsapi.ErrRouteInvalid) {
			t.Fatalf("route refused for a provider that cannot be cancelled for sure: %v", err)
		}
		r.route(t, r.a, "plain", "mock2", "failure")
		r.exec(t, r.a.biz, `update payment_routes set fallback_on = 'failure_or_timeout' where business_id = $1`, r.a.biz)
		r.plain.reset(timeout)
		it, err = r.create(r.a, 19000)
		if !sameCode(err, paymentsapi.ErrProviderUnavailable) || it.Status != "failed" {
			t.Fatalf("no ref deriver: %+v %v", it, err)
		}
		eq(t, r.attempts(t, r.a, it.ID), []string{"plain:unknown"})
		if _, cancels := r.plain.calls(); cancels != 0 {
			t.Fatal("cancel called on a provider without a derivable reference")
		}
	})

	t.Run("both failing closes the intent", func(t *testing.T) {
		r.route(t, r.a, "plain", "deriv", "failure")
		r.plain.reset(reject)
		r.deriv.reset(reject)
		it, err := r.create(r.a, 20000)
		if !sameCode(err, paymentsapi.ErrProviderUnavailable) || it.Status != "failed" {
			t.Fatalf("both failed: %+v %v", it, err)
		}
		eq(t, r.attempts(t, r.a, it.ID), []string{"plain:failed", "deriv:failed"})
	})

	t.Run("a resend after the switch never goes back to the primary", func(t *testing.T) {
		r.route(t, r.a, "plain", "mock2", "failure")
		r.plain.reset(nil)
		// A crash between the switch and the charge: the intent names the fallback and has no charge.
		id, order := uuid.Must(uuid.NewV7()), uuid.New()
		r.exec(t, r.a.biz, `insert into payment_intents (id, business_id, outlet_id, device_id, order_id, method_code, provider_code, amount, status, expires_at, created_by)
			values ($1, $2, $3, $4, $5, 'qris', 'mock2', 21000, 'pending', now() + interval '10 minutes', $6)`, id, r.a.biz, r.a.outlet, r.a.device, order, r.a.cashier)
		it, _, err := r.svc.Create(ctx, qrisDev(r.a), paymentsapi.CreateIntent{ID: id, OrderID: order, ActorID: r.a.cashier, MethodCode: "qris", Amount: 21000})
		if err != nil || it.ProviderCode != "mock2" || it.ProviderRef == "" {
			t.Fatalf("resend: %+v %v", it, err)
		}
		if c, _ := r.plain.calls(); c != 0 {
			t.Fatalf("the primary was asked after the switch: %d", c)
		}
	})

	t.Run("a route left pointing at a provider this server lacks", func(t *testing.T) {
		r.exec(t, r.a.biz, `delete from payment_routes where business_id = $1`, r.a.biz)
		r.exec(t, r.a.biz, `insert into payment_routes (business_id, method_code, provider_code, priority) values ($1, 'qris', 'ghost', 1), ($1, 'qris', 'mock2', 2)`, r.a.biz)
		it, err := r.create(r.a, 22000)
		if err != nil || it.ProviderCode != "mock2" {
			t.Fatalf("ghost primary: %+v %v", it, err)
		}
		eq(t, r.attempts(t, r.a, it.ID), []string{"ghost:failed", "mock2:charged"})
		r.exec(t, r.a.biz, `update payment_routes set provider_code = 'ghost2' where business_id = $1`, r.a.biz)
		if _, err := r.create(r.a, 23000); !sameCode(err, paymentsapi.ErrProviderUnavailable) {
			t.Fatalf("nothing usable: %v", err)
		}
	})

	t.Run("routes and attempts are private to the business", func(t *testing.T) {
		r.route(t, r.a, "deriv", "", "")
		r.deriv.reset(nil)
		got, err := r.svc.Routes(ctx, r.b.biz)
		if err != nil || got.Routes[0].Primary != "" {
			t.Fatalf("B sees A's route: %+v %v", got, err)
		}
		it, err := r.create(r.a, 24000)
		if err != nil {
			t.Fatal(err)
		}
		if list, err := r.svc.Attempts(ctx, r.b.biz, it.ID); err != nil || len(list) != 0 {
			t.Fatalf("B sees A's attempts: %v %v", list, err)
		}
	})
}

// A cancel that says "ok" proves nothing about a create still in flight, unless the adapter promises a
// tombstone: without that promise the fallback after a timeout is never used (review M3).
func TestPaymentTimeoutFallbackNeedsTombstone(t *testing.T) {
	r := newRouting(t)
	ctx := context.Background()
	// The server refuses to configure it for such a provider.
	if _, err := r.svc.SetRoute(ctx, r.a.biz, "qris", paymentsapi.RouteSet{Primary: "notomb", Fallback: "mock2", FallbackOn: "failure_or_timeout"}, r.by); !sameCode(err, paymentsapi.ErrRouteInvalid) {
		t.Fatalf("route for a provider without tombstone: %v", err)
	}
	// A route stored anyway (an older route, or a provider that lost the promise) is still not trusted.
	r.exec(t, r.a.biz, `insert into payment_routes (business_id, method_code, provider_code, priority, fallback_on) values ($1, 'qris', 'notomb', 1, 'failure_or_timeout'), ($1, 'qris', 'mock2', 2, 'failure_or_timeout')`, r.a.biz)
	r.notomb.reset(context.DeadlineExceeded)
	it, err := r.create(r.a, 14000)
	if !sameCode(err, paymentsapi.ErrProviderUnavailable) || it.Status != "failed" {
		t.Fatalf("no tombstone: %+v %v", it, err)
	}
	eq(t, r.attempts(t, r.a, it.ID), []string{"notomb:unknown"})
	if _, cancels := r.notomb.calls(); cancels != 0 {
		t.Fatalf("a cancel nobody can trust was relied on: %d", cancels)
	}
	// The charge that may exist keeps its reference on the failed intent, so late money maps to it
	// (an orphan payment) instead of being a stranger in reconciliation.
	if n := r.count(t, r.a.biz, `select count(*) from payment_intents where id = $1 and status = 'failed' and provider_ref = $2`, it.ID, "NOTOMB-"+it.ID.String()); n != 1 {
		t.Fatalf("failed intent lost the reference of the unanswered charge (%d)", n)
	}
}

// Two callers hold one pending intent: the first moves it to the fallback while the second's request to the
// old provider comes back later with a charge. That charge must not be stored on the new provider's intent.
func TestPaymentResendRacingFallbackStoresNoStrayCharge(t *testing.T) {
	r := newRouting(t)
	ctx := context.Background()
	r.route(t, r.a, "deriv", "mock2", "failure")
	id, order := uuid.Must(uuid.NewV7()), uuid.New()
	r.exec(t, r.a.biz, `insert into payment_intents (id, business_id, outlet_id, device_id, order_id, method_code, provider_code, amount, status, expires_at, created_by)
		values ($1, $2, $3, $4, $5, 'qris', 'deriv', 25000, 'pending', now() + interval '10 minutes', $6)`, id, r.a.biz, r.a.outlet, r.a.device, order, r.a.cashier)
	r.deriv.reset(nil)
	r.deriv.block, r.deriv.entered = make(chan struct{}), make(chan struct{}, 1)
	type res struct {
		it  paymentsapi.Intent
		err error
	}
	done := make(chan res, 1)
	go func() {
		it, _, err := r.svc.Create(ctx, qrisDev(r.a), paymentsapi.CreateIntent{ID: id, OrderID: order, ActorID: r.a.cashier, MethodCode: "qris", Amount: 25000})
		done <- res{it, err}
	}()
	<-r.deriv.entered
	// Caller A won the other way: the intent already moved to the fallback, which has no charge yet.
	r.exec(t, r.a.biz, `update payment_intents set provider_code = 'mock2' where id = $1`, id)
	close(r.deriv.block)
	got := <-done
	if got.err != nil {
		t.Fatalf("losing caller: %v", got.err)
	}
	if got.it.ProviderCode != "mock2" || got.it.ProviderRef != "" {
		t.Fatalf("the stray charge was stored: %+v", got.it)
	}
	if n := r.count(t, r.a.biz, `select count(*) from payment_intents where id = $1 and provider_ref is null and provider_code = 'mock2'`, id); n != 1 {
		t.Fatal("intent must stay on mock2 without a charge")
	}
	if _, cancels := r.deriv.calls(); cancels != 1 || r.deriv.cancelRef != "DERIV-"+id.String() {
		t.Fatalf("the stray charge was not cancelled: %d %q", cancels, r.deriv.cancelRef)
	}
	eq(t, r.attempts(t, r.a, id), []string{"deriv:failed"})
	// The database also refuses to change provider and set a reference in one statement.
	if _, err := r.d.Owner.Exec(ctx, `update payment_intents set provider_code = 'deriv', provider_ref = 'X-1' where id = $1`, id); err == nil {
		t.Fatal("provider_code and provider_ref must not change together")
	}
}

// Attempts of one intent are numbered under the intent's row lock: a crowd of resends never aborts a save.
func TestPaymentConcurrentAttemptsGetDistinctSeq(t *testing.T) {
	r := newRouting(t)
	ctx := context.Background()
	r.route(t, r.a, "plain", "mock2", "failure")
	r.plain.reset(fmt.Errorf("%w: refused", provider.ErrRejected))
	id, order := uuid.Must(uuid.NewV7()), uuid.New()
	r.exec(t, r.a.biz, `insert into payment_intents (id, business_id, outlet_id, device_id, order_id, method_code, provider_code, amount, status, expires_at, created_by)
		values ($1, $2, $3, $4, $5, 'qris', 'plain', 26000, 'pending', now() + interval '10 minutes', $6)`, id, r.a.biz, r.a.outlet, r.a.device, order, r.a.cashier)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := r.svc.Create(ctx, qrisDev(r.a), paymentsapi.CreateIntent{ID: id, OrderID: order, ActorID: r.a.cashier, MethodCode: "qris", Amount: 26000})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("a concurrent resend failed: %v", err)
		}
	}
	if n := r.count(t, r.a.biz, `select count(*) from payment_intents where id = $1 and provider_ref is not null and provider_code = 'mock2'`, id); n != 1 {
		t.Fatalf("intent should end charged on mock2 (%d)", n)
	}
}
