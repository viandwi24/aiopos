package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/billing/api"
	"pos/api/internal/core/billing/store"
	platform "pos/api/internal/core/platform/api"
)

// moduleTrialDays is the first-trial length of a module: the catalogue row, else the default.
func moduleTrialDays(ctx context.Context, q *store.Queries, key string) (int, *int64, error) {
	row, err := q.GetModulePrice(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return api.DefaultModuleTrialDays, nil, nil
	}
	if err != nil {
		return 0, nil, fmt.Errorf("module price: %w", err)
	}
	days := api.DefaultModuleTrialDays
	if row.TrialDays.Valid {
		days = int(row.TrialDays.Int32)
	}
	var price *int64
	if row.Price.Valid && row.Price.Int64 > 0 {
		v := row.Price.Int64
		price = &v
	}
	return days, price, nil
}

// TrialDays implements platform.ActivationGate.
func (s *Service) TrialDays(ctx context.Context, tx pgx.Tx, key string, _ int) (int, error) {
	days, _, err := moduleTrialDays(ctx, store.New(tx), key)
	return days, err
}

// Activate implements platform.ActivationGate: a module goes active without a trial only while it is
// paid, or when nothing about it was ever metered (docs/specs/billing.md "Masa coba" point 5).
func (s *Service) Activate(ctx context.Context, tx pgx.Tx, key string, h platform.ModuleHistory) (*time.Time, error) {
	if h.PaidUntil != nil && h.PaidUntil.After(s.now()) {
		return h.PaidUntil, nil
	}
	if !s.opt.Enforce {
		return h.PaidUntil, nil // trials only inform: a module after its trial stays on, with no payment required
	}
	_, price, err := moduleTrialDays(ctx, store.New(tx), key)
	if err != nil {
		return nil, err
	}
	if price != nil {
		return nil, api.ErrModulePaymentRequired
	}
	if h.TrialUsed || h.PaidUntil != nil {
		return nil, api.ErrModulePriceNotSet
	}
	return nil, nil // never metered and nothing to charge: as before billing existed
}

// StartPlanTrial implements api.Service.
func (s *Service) StartPlanTrial(ctx context.Context, businessID uuid.UUID, by platform.Actor) (api.Overview, error) {
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		now := s.now()
		plans, err := loadPlans(ctx, q)
		if err != nil {
			return err
		}
		if _, err := q.GetSubscriptionForUpdate(ctx, businessID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lock subscription: %w", err)
		}
		st, err := standingOf(ctx, q, businessID, now)
		if err != nil {
			return err
		}
		if st.grow() {
			return api.ErrPlanActive
		}
		if st.sub != nil && (st.sub.TrialUsed || st.sub.PaidUntil != nil) {
			return api.ErrTrialUsed
		}
		days := plans[api.PlanGrow].trialDays
		if days <= 0 {
			return api.ErrTrialUnavailable.WithDetail("Masa coba paket Tumbuh belum tersedia.")
		}
		outlets, err := q.CountActiveOutlets(ctx, businessID)
		if err != nil {
			return fmt.Errorf("count outlets: %w", err)
		}
		end := now.AddDate(0, 0, days)
		var paid *time.Time
		if st.sub != nil {
			paid = st.sub.PaidUntil
		}
		if err := q.UpsertSubscription(ctx, store.UpsertSubscriptionParams{
			BusinessID: businessID, Plan: api.PlanGrow, TrialEndsAt: &end, TrialUsed: true, PaidUntil: paid,
			OutletsBilled: max(int32(outlets), 1),
		}); err != nil {
			return fmt.Errorf("start trial: %w", err)
		}
		if err := q.SetBusinessPlan(ctx, store.SetBusinessPlanParams{BusinessID: businessID, Plan: api.PlanGrow}); err != nil {
			return fmt.Errorf("business plan: %w", err)
		}
		return s.audit(ctx, q, businessID, by, "billing.plan_trial_started", "subscription", uuid.Nil,
			map[string]any{"plan": api.PlanGrow, "trial_days": days, "trial_ends_at": end})
	})
	if err != nil {
		return api.Overview{}, err
	}
	return s.Overview(ctx, businessID)
}
