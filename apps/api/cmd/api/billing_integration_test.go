//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/billing"
	"pos/api/internal/core/billing/api"
	"pos/api/internal/core/billing/provider"
	"pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/dbtest"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/ext"
	"pos/api/internal/platform/modules"
	"pos/api/internal/platform/tenant"
)

var billingT0 = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

// Test prices only: nothing in the product decides a price (Q8), and the migration seeds none.
const (
	billingTestPlanPrice   = 1000
	billingTestModulePrice = 700
)

type billingWorld struct {
	db   *dbtest.DB
	run  *tenant.Runner
	svc  *billing.Service
	mods *platform.Modules
	mock provider.Mock
	now  time.Time
	biz  uuid.UUID
	biz2 uuid.UUID
}

func newBillingWorld(t *testing.T) *billingWorld { return newBillingWorldEnforce(t, true) }

// newBillingWorldEnforce builds the world with BILLING_ENFORCE on or off.
func newBillingWorldEnforce(t *testing.T, enforce bool) *billingWorld {
	t.Helper()
	ctx := context.Background()
	d := dbtest.New(t)
	cat, err := dbtest.LoadCatalog(ctx, d.Owner)
	if err != nil {
		t.Fatal(err)
	}
	g := dbtest.NewGenerator(cat, nil)
	w := &billingWorld{db: d, run: tenant.New(d.App), now: billingT0, mock: provider.Mock{Secret: []byte("0123456789abcdef-test-secret")}}
	for _, b := range []*uuid.UUID{&w.biz, &w.biz2} {
		*b = uuid.New()
		if err := g.Seed(ctx, d.Owner, *b); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		"truncate billing_unmatched_payments, billing_invoice_payments, billing_invoices", // the guards refuse delete, truncate is the fixture reset
		"delete from billing_subscriptions",
		"delete from business_modules", "delete from change_log", "delete from event_deliveries", "delete from outbox_events",
		"update businesses set plan = 'free'",
	} {
		if _, err := d.Owner.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	reg := modules.NewRegistry(events.NewBus(), ext.NewValidator())
	for _, m := range []modules.Manifest{
		{Key: "fnb.tables", Name: "Meja", Version: 1},
		{Key: "fnb.kds", Name: "KDS", Version: 1, DependsOn: []string{"fnb.tables"}},
	} {
		if err := reg.Register(modules.Module{Manifest: m}); err != nil {
			t.Fatal(err)
		}
	}
	clock := func() time.Time { return w.now }
	w.mods = platform.New(w.run, reg, clock)
	w.mock.Now = clock
	w.svc = billing.New(w.run, w.mods, billing.Options{Provider: w.mock, Simulator: true, Now: clock, Enforce: enforce})
	w.mods.SetGate(w.svc)
	return w
}

func billingCode(err error) string {
	var c apperr.Coded
	if errors.As(err, &c) {
		return c.Code()
	}
	return ""
}

func (w *billingWorld) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := w.db.Owner.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func (w *billingWorld) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := w.db.Owner.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (w *billingWorld) check(t *testing.T, biz uuid.UUID, res api.Resource, outlet uuid.UUID) error {
	t.Helper()
	return w.run.Tx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		return w.svc.Check(ctx, tx, biz, res, outlet)
	})
}

func (w *billingWorld) reportFrom(t *testing.T, biz uuid.UUID, from time.Time) error {
	t.Helper()
	return w.run.Tx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		return w.svc.CheckReportFrom(ctx, tx, biz, from)
	})
}

func (w *billingWorld) setPrices(t *testing.T) {
	t.Helper()
	w.exec(t, `update billing_plans set price_per_outlet = $1 where key = 'grow'`, billingTestPlanPrice)
	w.exec(t, `insert into billing_module_prices (module_key, price) values ('fnb.tables', $1) on conflict (module_key) do update set price = excluded.price`, billingTestModulePrice)
}

func (w *billingWorld) outletOf(t *testing.T, biz uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.db.Owner.QueryRow(context.Background(), `select id from outlets where business_id = $1 order by id limit 1`, biz).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// freeLimitsAtCurrentUsage sets the free plan limits to what the seeded business has now, so adding one
// more is over the limit whatever the fixtures hold.
func (w *billingWorld) freeLimitsAtCurrentUsage(t *testing.T) {
	t.Helper()
	w.exec(t, `update billing_plans set
		max_outlets = (select greatest(count(*), 1) from outlets where business_id = $1 and archived_at is null),
		max_users = (select greatest(count(*), 1) from memberships where business_id = $1 and status = 'active'),
		max_devices_per_outlet = (select greatest(coalesce(max(n), 0), 1) from (select count(*) n from devices where business_id = $1 and role = 'cashier' and revoked_at is null group by outlet_id) t)
		where key = 'free'`, w.biz)
	// the device limit needs an outlet that is at the limit: give the outlet one cashier device if it has none
	o := w.outletOf(t, w.biz)
	if w.count(t, `select count(*) from devices where business_id = $1 and outlet_id = $2 and role = 'cashier' and revoked_at is null`, w.biz, o) == 0 {
		t.Skip("fixtures hold no cashier device in the first outlet")
	}
	w.exec(t, `update billing_plans set max_devices_per_outlet = (select count(*) from devices where business_id = $1 and outlet_id = $2 and role = 'cashier' and revoked_at is null) where key = 'free'`, w.biz, o)
}

func TestFreePlanLimitsRefuseNewThingsOnly(t *testing.T) {
	w := newBillingWorld(t)
	w.freeLimitsAtCurrentUsage(t)
	o := w.outletOf(t, w.biz)
	for res, want := range map[api.Resource]string{
		api.ResourceOutlet: "plan_outlet_limit", api.ResourceUser: "plan_user_limit", api.ResourceDevice: "plan_device_limit",
	} {
		err := w.check(t, w.biz, res, o)
		if billingCode(err) != want {
			t.Fatalf("%s: got %v, want %s", res, err, want)
		}
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Detail() == "" {
			t.Fatalf("%s: the refusal needs a sentence for the owner", res)
		}
	}
	// One slot more: room again. Limits are data.
	w.exec(t, `update billing_plans set max_outlets = max_outlets + 1, max_users = max_users + 1, max_devices_per_outlet = max_devices_per_outlet + 1 where key = 'free'`)
	for _, res := range []api.Resource{api.ResourceOutlet, api.ResourceUser, api.ResourceDevice} {
		if err := w.check(t, w.biz, res, o); err != nil {
			t.Fatalf("%s with room: %v", res, err)
		}
	}
	// Unlimited (null) never refuses.
	w.exec(t, `update billing_plans set max_outlets = null, max_users = null, max_devices_per_outlet = null where key = 'free'`)
	for _, res := range []api.Resource{api.ResourceOutlet, api.ResourceUser, api.ResourceDevice} {
		if err := w.check(t, w.biz, res, o); err != nil {
			t.Fatalf("%s unlimited: %v", res, err)
		}
	}
}

func TestFreePlanSeedMatchesQ7AndNoPriceIsSeeded(t *testing.T) {
	d := dbtest.New(t) // a freshly migrated database: only what the migration seeds
	ctx := context.Background()
	var mo, mu, md, rm int
	var price *int64
	if err := d.Owner.QueryRow(ctx,
		`select max_outlets, max_users, max_devices_per_outlet, report_months from billing_plans where key = 'free'`).Scan(&mo, &mu, &md, &rm); err != nil {
		t.Fatal(err)
	}
	if mo != 1 || mu != 2 || md != 2 || rm != 12 {
		t.Fatalf("free limits %d/%d/%d/%d, want the Q7 recommendation 1/2/2/12", mo, mu, md, rm)
	}
	if err := d.Owner.QueryRow(ctx, `select price_per_outlet from billing_plans where key = 'grow'`).Scan(&price); err != nil {
		t.Fatal(err)
	}
	if price != nil {
		t.Fatalf("Tumbuh has a seeded price %d: prices are not decided (Q8)", *price)
	}
	var n int
	if err := d.Owner.QueryRow(ctx, `select count(*) from billing_module_prices`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d module prices seeded (%v)", n, err)
	}
	// The pos_app role may read the catalogue but never change it.
	if _, err := d.App.Exec(ctx, `update billing_plans set max_users = 99`); err == nil {
		t.Fatal("pos_app changed the plan catalogue")
	}
	if _, err := d.App.Exec(ctx, `insert into billing_module_prices (module_key, price) values ('x.y', 1)`); err == nil {
		t.Fatal("pos_app set a module price")
	}
	if _, err := d.App.Exec(ctx, `select count(*) from billing_plans`); err != nil {
		t.Fatalf("pos_app cannot read the plan catalogue: %v", err)
	}
}

func TestReportHistoryLimit(t *testing.T) {
	w := newBillingWorld(t)
	if err := w.reportFrom(t, w.biz, w.now.AddDate(0, -11, 0)); err != nil {
		t.Fatalf("11 months: %v", err)
	}
	err := w.reportFrom(t, w.biz, w.now.AddDate(0, -13, 0))
	if billingCode(err) != "plan_report_range" {
		t.Fatalf("13 months: got %v", err)
	}
	// Tumbuh (a trial counts) has no limit.
	if _, err := w.svc.StartPlanTrial(context.Background(), w.biz, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	if err := w.reportFrom(t, w.biz, w.now.AddDate(-5, 0, 0)); err != nil {
		t.Fatalf("trial: %v", err)
	}
}

func TestPlanTrialLifecycleAndNotice(t *testing.T) {
	w := newBillingWorld(t)
	ctx := context.Background()
	o, err := w.svc.Overview(ctx, w.biz)
	if err != nil {
		t.Fatal(err)
	}
	if o.Plan.State != api.StateFree || !o.Plan.CanTrial || o.Plan.PricePerOutlet != nil || len(o.Notices) != 0 {
		t.Fatalf("fresh business: %+v", o.Plan)
	}
	o, err = w.svc.StartPlanTrial(ctx, w.biz, platformapi.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if o.Plan.State != api.StateTrial || o.Plan.Key != api.PlanGrow || o.Plan.TrialDaysLeft != 14 || o.Plan.CanTrial {
		t.Fatalf("trial: %+v", o.Plan)
	}
	if _, err := w.svc.StartPlanTrial(ctx, w.biz, platformapi.Actor{}); billingCode(err) != "plan_already_active" {
		t.Fatalf("second start while running: %v", err)
	}
	if n := w.count(t, `select count(*) from businesses where id = $1 and plan = 'grow'`, w.biz); n != 1 {
		t.Fatal("businesses.plan was not brought in line")
	}
	// 11 days in: 3 days left, the notice appears. 10 days in: not yet.
	w.now = billingT0.AddDate(0, 0, 10)
	if o, _ = w.svc.Overview(ctx, w.biz); len(o.Notices) != 0 {
		t.Fatalf("4 days left should not notify: %+v", o.Notices)
	}
	w.now = billingT0.AddDate(0, 0, 11).Add(time.Hour)
	o, _ = w.svc.Overview(ctx, w.biz)
	if len(o.Notices) != 1 || o.Notices[0].Kind != "plan_trial_ending" || o.Notices[0].DaysLeft != 3 {
		t.Fatalf("notices: %+v", o.Notices)
	}
	// Over: back to free, the trial cannot be taken again, businesses.plan follows.
	w.now = billingT0.AddDate(0, 0, 15)
	o, _ = w.svc.Overview(ctx, w.biz)
	if o.Plan.State != api.StateLapsed || o.Plan.Key != api.PlanFree || o.Plan.CanTrial {
		t.Fatalf("after the trial: %+v", o.Plan)
	}
	if n := w.count(t, `select count(*) from businesses where id = $1 and plan = 'free'`, w.biz); n != 1 {
		t.Fatal("businesses.plan did not return to free")
	}
	if _, err := w.svc.StartPlanTrial(ctx, w.biz, platformapi.Actor{}); billingCode(err) != "trial_already_used" {
		t.Fatalf("second trial: %v", err)
	}
	// The other business is untouched.
	if o, _ = w.svc.Overview(ctx, w.biz2); o.Plan.State != api.StateFree || !o.Plan.CanTrial {
		t.Fatalf("other business: %+v", o.Plan)
	}
}

func TestLegacyGrowBusinessIsUnmeteredAndUnlimited(t *testing.T) {
	w := newBillingWorld(t)
	w.exec(t, `update businesses set plan = 'grow' where id = $1`, w.biz)
	w.freeLimitsAtCurrentUsage(t)
	o, err := w.svc.Overview(context.Background(), w.biz)
	if err != nil {
		t.Fatal(err)
	}
	if o.Plan.State != api.StateUnmetered || o.Plan.Key != api.PlanGrow || o.Plan.CanCheckout || o.Plan.CanTrial {
		t.Fatalf("legacy grow: %+v", o.Plan)
	}
	if err := w.check(t, w.biz, api.ResourceUser, uuid.Nil); err != nil {
		t.Fatalf("the demo business must not be limited: %v", err)
	}
	w.setPrices(t)
	if _, _, err := w.svc.CheckoutPlan(context.Background(), w.biz, platformapi.Actor{}); billingCode(err) != "plan_already_active" {
		t.Fatalf("checkout: %v", err)
	}
}

func (w *billingWorld) signed(t *testing.T, n provider.MockNotification) (http.Header, []byte) {
	t.Helper()
	body, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, w.mock.Sign(body, w.now))
	return h, body
}

func TestPlanInvoicePaidOnceAndIdempotent(t *testing.T) {
	w := newBillingWorld(t)
	ctx := context.Background()
	if _, _, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{}); billingCode(err) != "price_not_set" {
		t.Fatalf("no price yet: %v", err)
	}
	w.setPrices(t)
	inv, created, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil || !created {
		t.Fatalf("checkout: %v %v", created, err)
	}
	outlets := w.count(t, `select count(*) from outlets where business_id = $1 and archived_at is null`, w.biz)
	if inv.Status != api.InvoiceIssued || inv.UnitPrice != billingTestPlanPrice || inv.Amount != int64(billingTestPlanPrice*outlets) || inv.Outlets == nil || *inv.Outlets != outlets {
		t.Fatalf("invoice: %+v (outlets %d)", inv, outlets)
	}
	again, created, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil || created || again.ID != inv.ID {
		t.Fatalf("second checkout must return the open invoice: %+v %v %v", again, created, err)
	}

	// A wrong signature stores nothing and changes nothing; a stale timestamp is wrong too.
	body, _ := json.Marshal(provider.MockNotification{EventID: "e1", ProviderRef: inv.ProviderRef, Status: provider.StatusPaid, Amount: inv.Amount})
	bad := http.Header{}
	bad.Set(provider.MockSignatureHeader, "t=1,v1=deadbeef")
	if err := w.svc.HandleWebhook(ctx, "mock", bad, body); billingCode(err) != "invalid_signature" {
		t.Fatalf("bad signature: %v", err)
	}
	old := http.Header{}
	old.Set(provider.MockSignatureHeader, w.mock.Sign(body, w.now.Add(-time.Hour)))
	if err := w.svc.HandleWebhook(ctx, "mock", old, body); billingCode(err) != "invalid_signature" {
		t.Fatalf("stale signature: %v", err)
	}
	if err := w.svc.HandleWebhook(ctx, "other", bad, body); billingCode(err) != "provider_unknown" {
		t.Fatalf("unknown provider: %v", err)
	}
	// Wrong amount: refused, invoice still open.
	h, b := w.signed(t, provider.MockNotification{EventID: "e2", ProviderRef: inv.ProviderRef, Status: provider.StatusPaid, Amount: inv.Amount - 1})
	if err := w.svc.HandleWebhook(ctx, "mock", h, b); billingCode(err) != "amount_mismatch" {
		t.Fatalf("amount: %v", err)
	}
	// A failure notice and an unknown reference change nothing.
	h, b = w.signed(t, provider.MockNotification{EventID: "e3", ProviderRef: inv.ProviderRef, Status: provider.StatusFailed})
	if err := w.svc.HandleWebhook(ctx, "mock", h, b); err != nil {
		t.Fatalf("failed notice: %v", err)
	}
	h, b = w.signed(t, provider.MockNotification{EventID: "e4", ProviderRef: "MOCKINV-nope", Status: provider.StatusPaid, Amount: 5})
	if err := w.svc.HandleWebhook(ctx, "mock", h, b); billingCode(err) != "invoice_not_found" {
		t.Fatalf("unknown ref: %v", err)
	}
	if n := w.count(t, `select count(*) from billing_invoice_payments`); n != 0 {
		t.Fatalf("%d payments after refused notices", n)
	}

	// Two identical notifications at once: one payment.
	h, b = w.signed(t, provider.MockNotification{EventID: "e5", ProviderRef: inv.ProviderRef, Status: provider.StatusPaid, Amount: inv.Amount, OccurredAt: w.now})
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = w.svc.HandleWebhook(ctx, "mock", h, b) }()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("delivery %d: %v", i, err)
		}
	}
	if n := w.count(t, `select count(*) from billing_invoice_payments where business_id = $1`, w.biz); n != 1 {
		t.Fatalf("%d payments, want 1", n)
	}
	got, err := w.svc.GetInvoice(ctx, w.biz, inv.ID)
	if err != nil || got.Status != api.InvoicePaid || got.PaidAt == nil {
		t.Fatalf("paid invoice: %+v %v", got, err)
	}
	o, _ := w.svc.Overview(ctx, w.biz)
	wantUntil := billingT0.AddDate(0, 1, 0)
	if o.Plan.State != api.StatePaid || o.Plan.PaidUntil == nil || !o.Plan.PaidUntil.Equal(wantUntil) {
		t.Fatalf("plan after payment: %+v, want paid until %s", o.Plan, wantUntil)
	}
	// A later notification with a new event id for the same invoice changes nothing either.
	h, b = w.signed(t, provider.MockNotification{EventID: "e6", ProviderRef: inv.ProviderRef, Status: provider.StatusPaid, Amount: inv.Amount})
	if err := w.svc.HandleWebhook(ctx, "mock", h, b); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, `select count(*) from billing_invoice_payments`); n != 1 {
		t.Fatalf("%d payments after a repeat", n)
	}
	if _, err := w.svc.SimulatePay(ctx, w.biz, inv.ID); billingCode(err) != "invoice_not_open" {
		t.Fatalf("simulate a paid invoice: %v", err)
	}
	// Renewal starts from the end of the period that is running.
	next, _, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil || next.ID == inv.ID {
		t.Fatalf("renewal invoice: %+v %v", next, err)
	}
	if _, err := w.svc.SimulatePay(ctx, w.biz, next.ID); err != nil {
		t.Fatal(err)
	}
	o, _ = w.svc.Overview(ctx, w.biz)
	if !o.Plan.PaidUntil.Equal(wantUntil.AddDate(0, 1, 0)) {
		t.Fatalf("renewal until %v", o.Plan.PaidUntil)
	}
	// Paid up to a date: free again after it passes.
	w.now = wantUntil.AddDate(0, 2, 1)
	if o, _ = w.svc.Overview(ctx, w.biz); o.Plan.State != api.StateLapsed || o.Plan.Key != api.PlanFree {
		t.Fatalf("after the period: %+v", o.Plan)
	}
}

func TestInvoicesAreAppendOnlyAndVoidOnlyWhileOpen(t *testing.T) {
	w := newBillingWorld(t)
	ctx := context.Background()
	w.setPrices(t)
	inv, _, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	// The database refuses deletes and edits, even for the owner role.
	if _, err := w.db.Owner.Exec(ctx, `delete from billing_invoices where id = $1`, inv.ID); err == nil {
		t.Fatal("an invoice was deleted")
	}
	if _, err := w.db.Owner.Exec(ctx, `update billing_invoices set amount = 1 where id = $1`, inv.ID); err == nil {
		t.Fatal("an invoice amount was edited")
	}
	voided, err := w.svc.VoidInvoice(ctx, w.biz, inv.ID, platformapi.Actor{})
	if err != nil || voided.Status != api.InvoiceVoid || voided.VoidedAt == nil {
		t.Fatalf("void: %+v %v", voided, err)
	}
	if _, err := w.svc.VoidInvoice(ctx, w.biz, inv.ID, platformapi.Actor{}); billingCode(err) != "invoice_not_open" {
		t.Fatalf("void twice: %v", err)
	}
	if _, err := w.db.Owner.Exec(ctx, `update billing_invoices set status = 'issued', voided_at = null where id = $1`, inv.ID); err == nil {
		t.Fatal("a void invoice was reopened")
	}
	// A void invoice cannot be paid, and a new one can be made.
	h, b := w.signed(t, provider.MockNotification{EventID: "v1", ProviderRef: inv.ProviderRef, Status: provider.StatusPaid, Amount: inv.Amount})
	if err := w.svc.HandleWebhook(ctx, "mock", h, b); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, `select count(*) from billing_invoice_payments`); n != 0 {
		t.Fatal("a void invoice was paid")
	}
	if _, created, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{}); err != nil || !created {
		t.Fatalf("new invoice after void: %v %v", created, err)
	}
	// Payments are append-only too.
	other, _, _ := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if _, err := w.svc.SimulatePay(ctx, w.biz, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Owner.Exec(ctx, `delete from billing_invoice_payments`); err == nil {
		t.Fatal("a payment was deleted")
	}
}

func TestModuleTrialThenPaymentRequiredThenPaid(t *testing.T) {
	w := newBillingWorld(t)
	ctx := context.Background()
	by := platformapi.Actor{}
	m, err := w.mods.Enable(ctx, w.biz, "fnb.tables", by)
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != platformapi.StatusTrial || m.TrialEndsAt == nil || !m.TrialEndsAt.Equal(billingT0.AddDate(0, 0, 14)) {
		t.Fatalf("first enable must be a 14 day trial: %+v", m)
	}
	// Notice 3 days before the end.
	w.now = billingT0.AddDate(0, 0, 11).Add(time.Minute)
	o, err := w.svc.Overview(ctx, w.biz)
	if err != nil {
		t.Fatal(err)
	}
	var notice *api.Notice
	for i := range o.Notices {
		if o.Notices[i].Subject == "fnb.tables" {
			notice = &o.Notices[i]
		}
	}
	if notice == nil || notice.Kind != "module_trial_ending" || notice.DaysLeft != 3 {
		t.Fatalf("notices: %+v", o.Notices)
	}
	// Trial over: disabled, not paid, so it does not come back by itself.
	w.now = billingT0.AddDate(0, 0, 15)
	err = w.run.Tx(ctx, w.biz, func(ctx context.Context, tx pgx.Tx) error {
		keys, err := w.mods.ActiveKeys(tenant.WithBusiness(ctx, w.biz), tx)
		if keys["fnb.tables"] {
			t.Fatal("the module still runs after its trial")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.mods.Enable(ctx, w.biz, "fnb.tables", by); billingCode(err) != "module_price_not_set" {
		t.Fatalf("enable after the trial without a price: %v", err)
	}
	w.setPrices(t)
	if _, err := w.mods.Enable(ctx, w.biz, "fnb.tables", by); billingCode(err) != "module_payment_required" {
		t.Fatalf("enable after the trial: %v", err)
	}
	// Dependencies are checked when the invoice is made.
	if _, _, err := w.svc.CheckoutModule(ctx, w.biz, "fnb.nope", by); billingCode(err) != "module_unknown" {
		t.Fatalf("unknown module: %v", err)
	}
	inv, created, err := w.svc.CheckoutModule(ctx, w.biz, "fnb.tables", by)
	if err != nil || !created || inv.Amount != billingTestModulePrice || inv.Kind != api.KindModule || inv.SubjectName != "Meja" {
		t.Fatalf("module invoice: %+v %v", inv, err)
	}
	if _, err := w.svc.SimulatePay(ctx, w.biz, inv.ID); err != nil {
		t.Fatal(err)
	}
	until := w.now.AddDate(0, 1, 0)
	mods, _ := w.mods.List(ctx, w.biz)
	var tables platformapi.BusinessModule
	for _, x := range mods {
		if x.Key == "fnb.tables" {
			tables = x
		}
	}
	if tables.Status != platformapi.StatusActive || tables.PaidUntil == nil || !tables.PaidUntil.Equal(until) {
		t.Fatalf("paid module: %+v", tables)
	}
	// Devices learn the end of the paid period through change_log.
	if n := w.count(t, `select count(*) from change_log where business_id = $1 and entity = 'business_module'`, w.biz); n == 0 {
		t.Fatal("tablets were not told")
	}
	// Switch off and on inside the paid period: free. After it: payment again.
	if _, err := w.mods.Disable(ctx, w.biz, "fnb.tables", by); err != nil {
		t.Fatal(err)
	}
	if m, err := w.mods.Enable(ctx, w.biz, "fnb.tables", by); err != nil || m.Status != platformapi.StatusActive {
		t.Fatalf("re-enable while paid: %+v %v", m, err)
	}
	w.now = until.Add(time.Hour)
	if _, err := w.mods.Disable(ctx, w.biz, "fnb.tables", by); err != nil {
		t.Fatal(err)
	}
	if _, err := w.mods.Enable(ctx, w.biz, "fnb.tables", by); billingCode(err) != "module_payment_required" {
		t.Fatalf("enable after the paid period: %v", err)
	}
	// A module the business never tried and nobody priced stays as before billing: free to switch on after a trial-less start.
	if o, _ = w.svc.Overview(ctx, w.biz2); len(o.Modules) != 2 || o.Modules[0].Action != "trial" {
		t.Fatalf("overview modules: %+v", o.Modules)
	}
}

func TestInvoicesOfOneBusinessAreInvisibleToAnother(t *testing.T) {
	w := newBillingWorld(t)
	ctx := context.Background()
	w.setPrices(t)
	inv, _, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.GetInvoice(ctx, w.biz2, inv.ID); billingCode(err) != "invoice_not_found" {
		t.Fatalf("another business read the invoice: %v", err)
	}
	if _, err := w.svc.SimulatePay(ctx, w.biz2, inv.ID); billingCode(err) != "invoice_not_found" {
		t.Fatalf("another business paid the invoice: %v", err)
	}
	if _, err := w.svc.VoidInvoice(ctx, w.biz2, inv.ID, platformapi.Actor{}); billingCode(err) != "invoice_not_found" {
		t.Fatalf("another business voided the invoice: %v", err)
	}
	if list, _ := w.svc.ListInvoices(ctx, w.biz2); len(list) != 0 {
		t.Fatalf("other business lists %d invoices", len(list))
	}
	// As pos_app, with no business and with the other business, the rows are not there.
	for _, biz := range []uuid.UUID{w.biz2} {
		var n int
		err := w.run.ReadTx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from billing_invoices`).Scan(&n)
		})
		if err != nil || n != 0 {
			t.Fatalf("RLS: %d invoices visible to the other business (%v)", n, err)
		}
	}
	var n int
	if err := w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from billing_invoices`).Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("RLS: %d invoices visible with no business (%v)", n, err)
	}
	// The lookup function names the business of one reference and nothing else.
	var got uuid.UUID
	_ = w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select billing_invoice_business('mock', $1)`, inv.ProviderRef).Scan(&got)
	})
	if got != w.biz {
		t.Fatalf("lookup gave %s, want %s", got, w.biz)
	}
	if w.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update billing_invoices set status = 'void', voided_at = now()`)
		return err
	}) != nil {
		return
	}
	if w.count(t, `select count(*) from billing_invoices where status = 'void'`) != 0 {
		t.Fatal("a no-business transaction changed an invoice")
	}
}

func TestCheckoutWithoutProviderIsUnavailable(t *testing.T) {
	w := newBillingWorld(t)
	w.setPrices(t)
	svc := billing.New(w.run, w.mods, billing.Options{Now: func() time.Time { return w.now }})
	if _, _, err := svc.CheckoutPlan(context.Background(), w.biz, platformapi.Actor{}); billingCode(err) != "service_unavailable" {
		t.Fatalf("no provider: %v", err)
	}
	if _, err := svc.SimulatePay(context.Background(), w.biz, uuid.New()); billingCode(err) != "simulator_disabled" {
		t.Fatalf("simulator without a provider: %v", err)
	}
}

// BILLING_ENFORCE off (the default while prices are undecided): trials and limits only inform.
func TestWithoutEnforcementTrialsAndLimitsOnlyInform(t *testing.T) {
	w := newBillingWorldEnforce(t, false)
	ctx := context.Background()
	by := platformapi.Actor{}
	w.freeLimitsAtCurrentUsage(t)
	o := w.outletOf(t, w.biz)
	// Over every free limit: nothing is refused, the usage still shows.
	for _, res := range []api.Resource{api.ResourceOutlet, api.ResourceUser, api.ResourceDevice} {
		if err := w.check(t, w.biz, res, o); err != nil {
			t.Fatalf("%s refused while not enforcing: %v", res, err)
		}
	}
	if err := w.reportFrom(t, w.biz, billingT0.AddDate(-5, 0, 0)); err != nil {
		t.Fatalf("report range refused while not enforcing: %v", err)
	}
	ov, err := w.svc.Overview(ctx, w.biz)
	if err != nil || ov.Enforced || ov.Limits.MaxOutlets == nil {
		t.Fatalf("overview must say it does not enforce and still show the limits: %+v %v", ov, err)
	}
	// A module trial still shows its notice, but the module stays on after the end and can be switched on again.
	if m, err := w.mods.Enable(ctx, w.biz, "fnb.tables", by); err != nil || m.Status != platformapi.StatusTrial {
		t.Fatalf("first enable: %+v %v", m, err)
	}
	w.now = billingT0.AddDate(0, 0, 11).Add(time.Minute)
	if ov, err = w.svc.Overview(ctx, w.biz); err != nil || len(ov.Notices) != 1 || ov.Notices[0].DaysLeft != 3 {
		t.Fatalf("the notice must still show: %+v %v", ov.Notices, err)
	}
	w.now = billingT0.AddDate(0, 0, 40)
	err = w.run.Tx(ctx, w.biz, func(ctx context.Context, tx pgx.Tx) error {
		keys, err := w.mods.ActiveKeys(tenant.WithBusiness(ctx, w.biz), tx)
		if !keys["fnb.tables"] {
			t.Fatal("the module went off after its trial while billing does not enforce")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.mods.Disable(ctx, w.biz, "fnb.tables", by); err != nil {
		t.Fatal(err)
	}
	if _, err := w.mods.Enable(ctx, w.biz, "fnb.tables", by); err != nil {
		t.Fatalf("enable after the trial must not need payment while not enforcing: %v", err)
	}
	if w.mods.Expires() {
		t.Fatal("Expires must be false")
	}
}

func TestUnmatchedPaymentsAreKeptNotDropped(t *testing.T) {
	w := newBillingWorld(t)
	ctx := context.Background()
	w.setPrices(t)
	inv, _, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	// Wrong amount: 422 as before, and now the notice is kept.
	h, b := w.signed(t, provider.MockNotification{EventID: "m1", ProviderRef: inv.ProviderRef, Status: provider.StatusPaid, Amount: inv.Amount - 1})
	if err := w.svc.HandleWebhook(ctx, "mock", h, b); billingCode(err) != "amount_mismatch" {
		t.Fatalf("amount: %v", err)
	}
	h, b = w.signed(t, provider.MockNotification{EventID: "m1", ProviderRef: inv.ProviderRef, Status: provider.StatusPaid, Amount: inv.Amount - 1})
	_ = w.svc.HandleWebhook(ctx, "mock", h, b) // a retry of the same event keeps one row
	if n := w.count(t, `select count(*) from billing_unmatched_payments where reason = 'amount_mismatch' and business_id = $1`, w.biz); n != 1 {
		t.Fatalf("%d unmatched rows for a mismatch, want 1", n)
	}
	if n := w.count(t, `select count(*) from billing_invoice_payments`); n != 0 {
		t.Fatalf("a mismatch must not pay the invoice (%d payments)", n)
	}
	// Void, then a valid payment for the voided invoice arrives.
	if _, err := w.svc.VoidInvoice(ctx, w.biz, inv.ID, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	h, b = w.signed(t, provider.MockNotification{EventID: "m2", ProviderRef: inv.ProviderRef, Status: provider.StatusPaid, Amount: inv.Amount})
	if err := w.svc.HandleWebhook(ctx, "mock", h, b); err != nil {
		t.Fatalf("a valid notice for a void invoice answers ok: %v", err)
	}
	_ = w.svc.HandleWebhook(ctx, "mock", h, b)
	if n := w.count(t, `select count(*) from billing_unmatched_payments where reason = 'invoice_void'`); n != 1 {
		t.Fatalf("%d unmatched rows for a void invoice, want 1", n)
	}
	if n := w.count(t, `select count(*) from audit_log where action = 'billing.payment_unmatched' and business_id = $1`, w.biz); n != 2 {
		t.Fatalf("%d audit rows, want 2", n)
	}
	ov, err := w.svc.Overview(ctx, w.biz)
	if err != nil || len(ov.Unmatched) != 2 {
		t.Fatalf("overview unmatched: %+v %v", ov.Unmatched, err)
	}
	// Paid once, then another event for the same invoice: kept, while a repeat of the first changes nothing.
	inv2, _, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	h1, b1 := w.signed(t, provider.MockNotification{EventID: "p1", ProviderRef: inv2.ProviderRef, Status: provider.StatusPaid, Amount: inv2.Amount})
	if err := w.svc.HandleWebhook(ctx, "mock", h1, b1); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.HandleWebhook(ctx, "mock", h1, b1); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, `select count(*) from billing_unmatched_payments`); n != 2 {
		t.Fatalf("a repeat of the paying event must not be kept (%d rows)", n)
	}
	h2, b2 := w.signed(t, provider.MockNotification{EventID: "p2", ProviderRef: inv2.ProviderRef, Status: provider.StatusPaid, Amount: inv2.Amount})
	if err := w.svc.HandleWebhook(ctx, "mock", h2, b2); err != nil {
		t.Fatal(err)
	}
	if n := w.count(t, `select count(*) from billing_unmatched_payments where reason = 'invoice_paid'`); n != 1 {
		t.Fatalf("a second event for a paid invoice must be kept (%d)", n)
	}
	// Append-only, and invisible to the other business.
	if _, err := w.db.Owner.Exec(ctx, `update billing_unmatched_payments set amount = 1`); err == nil {
		t.Fatal("unmatched payments can be updated")
	}
	if n := w.count(t, `select count(*) from billing_unmatched_payments where business_id = $1`, w.biz2); n != 0 {
		t.Fatal("seeded business 2 has unmatched payments")
	}
}

func TestStaleOpenInvoiceIsReplaced(t *testing.T) {
	w := newBillingWorld(t)
	ctx := context.Background()
	w.setPrices(t)
	inv, _, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	// The price moved: asking again voids the old invoice and issues one at the new price.
	w.exec(t, `update billing_plans set price_per_outlet = $1 where key = 'grow'`, billingTestPlanPrice+500)
	next, created, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil || !created || next.ID == inv.ID || next.UnitPrice != billingTestPlanPrice+500 {
		t.Fatalf("a new price must give a new invoice: %+v %v %v", next, created, err)
	}
	if n := w.count(t, `select count(*) from billing_invoices where id = $1 and status = 'void'`, inv.ID); n != 1 {
		t.Fatal("the old invoice must be void")
	}
	// Older than the TTL: replaced too.
	w.now = w.now.AddDate(0, 0, 15)
	old, created, err := w.svc.CheckoutPlan(ctx, w.biz, platformapi.Actor{})
	if err != nil || !created || old.ID == next.ID {
		t.Fatalf("an old open invoice must be replaced: %+v %v %v", old, created, err)
	}
}
