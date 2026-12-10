// Package billing implements plan limits, trials, subscriptions and invoices
// (docs/specs/billing.md). Prices are data that nobody has decided yet (Q8): nothing here invents one.
package billing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/billing/api"
	"pos/api/internal/core/billing/provider"
	"pos/api/internal/core/billing/store"
	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/platform/tenant"
)

// Options of the service.
type Options struct {
	// Provider collects the invoices. Nil: invoices cannot be made (checkout answers 503).
	Provider provider.Provider
	// Simulator turns on SimulatePay; only with the mock provider.
	Simulator bool
	// Enforce is BILLING_ENFORCE. Off (the default while prices are undecided): trials and limits inform only,
	// no module or plan limit refuses anything and an ended trial leaves modules on.
	Enforce bool
	// Now is time.Now in production.
	Now func() time.Time
	Log *slog.Logger
}

// Service implements api.Service, api.Limits and platform.ActivationGate.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
	opt     Options
}

var (
	_ api.Service             = (*Service)(nil)
	_ api.Limits              = (*Service)(nil)
	_ platform.ActivationGate = (*Service)(nil)
)

// New returns the billing service. modules is the module switch of core/platform.
func New(run *tenant.Runner, modules platform.Modules, opt Options) *Service {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	return &Service{run: run, modules: modules, opt: opt}
}

// Enforced implements platform.ActivationGate.
func (s *Service) Enforced() bool { return s.opt.Enforce }

func (s *Service) now() time.Time { return s.opt.Now().UTC() }

// plan is a row of billing_plans with its nullable columns as pointers.
type plan struct {
	key, name     string
	price         *int64
	limits        api.PlanLimits
	trialDays     int
	pricePositive bool
}

func intp(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int32)
	return &n
}

func loadPlans(ctx context.Context, q *store.Queries) (map[string]plan, error) {
	rows, err := q.ListPlans(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	out := make(map[string]plan, len(rows))
	for _, r := range rows {
		p := plan{key: r.Key, name: r.Name, trialDays: int(r.TrialDays), limits: api.PlanLimits{
			MaxOutlets: intp(r.MaxOutlets), MaxUsers: intp(r.MaxUsers),
			MaxDevicesPerOutlet: intp(r.MaxDevicesPerOutlet), ReportMonths: intp(r.ReportMonths),
		}}
		if r.PricePerOutlet.Valid && r.PricePerOutlet.Int64 > 0 {
			v := r.PricePerOutlet.Int64
			p.price, p.pricePositive = &v, true
		}
		out[r.Key] = p
	}
	for _, k := range []string{api.PlanFree, api.PlanGrow} {
		if _, ok := out[k]; !ok {
			return nil, fmt.Errorf("billing_plans has no row %q", k)
		}
	}
	return out, nil
}

// standing is the plan a business has at one moment (spec: "Paket efektif").
type standing struct {
	plan      string // effective: free or grow
	state     string
	trialEnds *time.Time
	paidUntil *time.Time
	sub       *store.GetSubscriptionRow // nil: no subscription row
}

func (s standing) grow() bool { return s.plan == api.PlanGrow }

// standingOf reads the subscription and the plan of the business; it is lazy about ends, like
// platform.ActiveKeys, so nothing waits for a job.
func standingOf(ctx context.Context, q *store.Queries, businessID uuid.UUID, now time.Time) (standing, error) {
	sub, err := q.GetSubscription(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		bp, err := q.GetBusinessPlan(ctx, businessID)
		if err != nil {
			return standing{}, fmt.Errorf("business plan: %w", err)
		}
		if bp == api.PlanGrow {
			return standing{plan: api.PlanGrow, state: api.StateUnmetered}, nil
		}
		return standing{plan: api.PlanFree, state: api.StateFree}, nil
	}
	if err != nil {
		return standing{}, fmt.Errorf("subscription: %w", err)
	}
	st := standing{sub: &sub, trialEnds: sub.TrialEndsAt, paidUntil: sub.PaidUntil}
	switch {
	case sub.PaidUntil != nil && sub.PaidUntil.After(now):
		st.plan, st.state = api.PlanGrow, api.StatePaid
	case sub.TrialEndsAt != nil && sub.TrialEndsAt.After(now):
		st.plan, st.state = api.PlanGrow, api.StateTrial
	case sub.TrialUsed || sub.PaidUntil != nil:
		st.plan, st.state = api.PlanFree, api.StateLapsed
	default:
		st.plan, st.state = api.PlanFree, api.StateFree
	}
	return st, nil
}

// daysLeft counts whole days up to end, rounded up, never below 0.
func daysLeft(end, now time.Time) int {
	if !end.After(now) {
		return 0
	}
	return int((end.Sub(now) + 24*time.Hour - 1) / (24 * time.Hour))
}

// Overview implements api.Service.
func (s *Service) Overview(ctx context.Context, businessID uuid.UUID) (api.Overview, error) {
	mods, err := s.modules.List(ctx, businessID)
	if err != nil {
		return api.Overview{}, err
	}
	var out api.Overview
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		now := s.now()
		plans, err := loadPlans(ctx, q)
		if err != nil {
			return err
		}
		st, err := standingOf(ctx, q, businessID, now)
		if err != nil {
			return err
		}
		// A trial or period that ended leaves businesses.plan behind: bring it in line (the profile shows it).
		if st.sub != nil {
			if err := q.SetBusinessPlan(ctx, store.SetBusinessPlanParams{BusinessID: businessID, Plan: st.plan}); err != nil {
				return fmt.Errorf("sync business plan: %w", err)
			}
		}
		cur, grow := plans[st.plan], plans[api.PlanGrow]
		out.Provider, out.Simulator = s.providerCode(), s.opt.Simulator
		out.Plan = api.PlanView{
			Key: st.plan, Name: cur.name, State: st.state, TrialEndsAt: st.trialEnds, PaidUntil: st.paidUntil,
			OutletsBilled: 1, PricePerOutlet: grow.price, TrialDays: grow.trialDays,
			CanTrial:    !st.grow() && (st.sub == nil || (!st.sub.TrialUsed && st.sub.PaidUntil == nil)) && grow.trialDays > 0,
			CanCheckout: st.state != api.StateUnmetered,
		}
		if st.sub != nil {
			out.Plan.OutletsBilled = int(st.sub.OutletsBilled)
		}
		if st.state == api.StateTrial && st.trialEnds != nil {
			out.Plan.TrialDaysLeft = daysLeft(*st.trialEnds, now)
			if out.Plan.TrialDaysLeft <= api.NoticeDays {
				out.Notices = append(out.Notices, api.Notice{Kind: "plan_trial_ending", Subject: api.PlanGrow, Name: grow.name,
					EndsAt: *st.trialEnds, DaysLeft: out.Plan.TrialDaysLeft})
			}
		}
		out.Limits = cur.limits
		if out.Usage, err = usageOf(ctx, q, businessID); err != nil {
			return err
		}
		prices, err := q.ListModulePrices(ctx)
		if err != nil {
			return fmt.Errorf("module prices: %w", err)
		}
		byKey := map[string]store.ListModulePricesRow{}
		for _, p := range prices {
			byKey[p.ModuleKey] = p
		}
		for _, m := range mods {
			v := api.ModuleView{Key: m.Key, Name: m.Name, Status: m.Status, TrialEndsAt: m.TrialEndsAt, PaidUntil: m.PaidUntil,
				TrialDays: api.DefaultModuleTrialDays}
			if p, ok := byKey[m.Key]; ok {
				if p.Price.Valid && p.Price.Int64 > 0 {
					price := p.Price.Int64
					v.Price = &price
				}
				if p.TrialDays.Valid {
					v.TrialDays = int(p.TrialDays.Int32)
				}
			}
			if m.Status == platform.StatusTrial && m.TrialEndsAt != nil {
				v.TrialDaysLeft = daysLeft(*m.TrialEndsAt, now)
				if v.TrialDaysLeft <= api.NoticeDays {
					out.Notices = append(out.Notices, api.Notice{Kind: "module_trial_ending", Subject: m.Key, Name: m.Name,
						EndsAt: *m.TrialEndsAt, DaysLeft: v.TrialDaysLeft})
				}
			}
			v.Action = moduleAction(m, v)
			out.Modules = append(out.Modules, v)
		}
		bundles, err := q.ListBundles(ctx)
		if err != nil {
			return fmt.Errorf("bundles: %w", err)
		}
		for _, b := range bundles {
			if !b.DiscountBps.Valid {
				continue // not set yet: not offered
			}
			v := api.Bundle{Months: int(b.Months), DiscountBP: int(b.DiscountBps.Int32)}
			if grow.price != nil && *grow.price > 0 {
				qt := QuoteBundle(*grow.price, max(out.Usage.Outlets, 1), v.Months, v.DiscountBP)
				v.Quote = &qt
			}
			out.Bundles = append(out.Bundles, v)
		}
		rows, err := q.ListInvoices(ctx, store.ListInvoicesParams{BusinessID: businessID, MaxRows: 10})
		if err != nil {
			return fmt.Errorf("invoices: %w", err)
		}
		out.Invoices = s.invoices(rows, mods)
		out.Enforced = s.opt.Enforce
		un, err := q.ListUnmatchedPayments(ctx, store.ListUnmatchedPaymentsParams{BusinessID: businessID, MaxRows: 20})
		if err != nil {
			return fmt.Errorf("unmatched payments: %w", err)
		}
		for _, u := range un {
			out.Unmatched = append(out.Unmatched, api.UnmatchedPayment{ID: u.ID, InvoiceID: u.InvoiceID, InvoiceNumber: u.Number,
				EventID: u.ProviderEventID, Amount: u.Amount, InvoiceAmount: u.InvoiceAmount, Reason: u.Reason, PaidAt: u.PaidAt, ReceivedAt: u.CreatedAt})
		}
		return nil
	})
	return out, err
}

// moduleAction says what the owner may do with a module now: "trial" (never switched on, trial
// days exist), "checkout" (an invoice makes sense) or "none" (running and not metered).
func moduleAction(m platform.BusinessModule, v api.ModuleView) string {
	switch {
	case m.Status == platform.StatusActive && m.PaidUntil == nil:
		return "none"
	case m.Status == platform.StatusDisabled && m.EnabledAt == nil && v.TrialDays > 0:
		return "trial"
	default:
		return "checkout"
	}
}

func (s *Service) providerCode() string {
	if s.opt.Provider == nil {
		return ""
	}
	return s.opt.Provider.Code()
}

func usageOf(ctx context.Context, q *store.Queries, businessID uuid.UUID) (api.Usage, error) {
	var u api.Usage
	var err error
	n, err := q.CountActiveOutlets(ctx, businessID)
	if err != nil {
		return u, fmt.Errorf("count outlets: %w", err)
	}
	u.Outlets = int(n)
	n, err = q.CountActiveUsers(ctx, businessID)
	if err != nil {
		return u, fmt.Errorf("count users: %w", err)
	}
	u.Users = int(n)
	n, err = q.MaxCashierDevicesPerOutlet(ctx, businessID)
	if err != nil {
		return u, fmt.Errorf("count devices: %w", err)
	}
	u.MaxDevicesPerOutlet = int(n)
	return u, nil
}
