package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pos/api/internal/core/billing/api"
	"pos/api/internal/core/billing/provider"
	"pos/api/internal/core/billing/store"
	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/platform/apperr"
)

// HandleWebhook implements api.Service. Order: signature, business of the invoice, lock the invoice,
// repeats change nothing, amount must match, then the payment, the invoice and the entitlement are
// written in one transaction.
func (s *Service) HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error {
	p := s.opt.Provider
	if p == nil || p.Code() != providerCode {
		return api.ErrProviderUnknown
	}
	ev, err := p.ParseWebhook(h, body)
	if err != nil {
		if errors.Is(err, provider.ErrSignature) {
			s.opt.Log.Warn("billing webhook rejected", "provider", providerCode, "err", err)
			return api.ErrInvalidSignature
		}
		return apperr.ErrBadRequest.WithDetail("Notifikasi tidak dikenali.")
	}
	if ev.Status != provider.StatusPaid {
		return nil // only payment changes anything; the invoice stays open
	}

	var businessID uuid.UUID
	err = s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		businessID, err = store.New(tx).InvoiceBusiness(ctx, store.InvoiceBusinessParams{Provider: providerCode, ProviderRef: ev.ProviderRef})
		return err
	})
	if err != nil {
		return fmt.Errorf("billing webhook lookup: %w", err)
	}
	if businessID == uuid.Nil {
		return api.ErrInvoiceNotFound
	}

	var mismatch error
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		inv, err := q.GetInvoiceByRefForUpdate(ctx, store.GetInvoiceByRefForUpdateParams{
			BusinessID: businessID, Provider: providerCode, ProviderRef: ev.ProviderRef})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrInvoiceNotFound
		}
		if err != nil {
			return fmt.Errorf("lock invoice: %w", err)
		}
		if inv.Status != api.InvoiceIssued {
			// The same event again changes nothing. Another event for an invoice that is void or already paid is
			// money the provider holds that nothing here accounts for: keep it, append-only, for the owner to settle.
			seen, err := q.PaymentEventExists(ctx, store.PaymentEventExistsParams{Provider: providerCode, ProviderEventID: ev.EventID})
			if err != nil {
				return fmt.Errorf("payment event: %w", err)
			}
			if seen {
				return nil
			}
			reason := api.UnmatchedPaid
			if inv.Status == api.InvoiceVoid {
				reason = api.UnmatchedVoid
			}
			return s.keepUnmatched(ctx, q, inv, providerCode, ev, reason)
		}
		if ev.Amount != inv.Amount {
			// Keep it (the commit below), then answer 422 so the provider sees the refusal.
			mismatch = api.ErrAmountMismatch.WithDetail("Jumlah %d tidak sama dengan faktur %s.", ev.Amount, inv.Number)
			return s.keepUnmatched(ctx, q, inv, providerCode, ev, api.UnmatchedMismatch)
		}
		now := s.now()
		start, until, err := s.grant(ctx, tx, q, inv, now)
		if err != nil {
			return err
		}
		if err := q.InsertInvoicePayment(ctx, store.InsertInvoicePaymentParams{
			ID: uuid.Must(uuid.NewV7()), BusinessID: businessID, InvoiceID: inv.ID, Provider: providerCode,
			ProviderEventID: ev.EventID, Amount: inv.Amount, PaidAt: ev.OccurredAt, PeriodStart: start, PeriodEnd: until,
		}); err != nil {
			return fmt.Errorf("insert payment: %w", err)
		}
		if err := q.MarkInvoicePaid(ctx, store.MarkInvoicePaidParams{BusinessID: businessID, ID: inv.ID, PaidAt: &now}); err != nil {
			return fmt.Errorf("mark paid: %w", err)
		}
		return s.audit(ctx, q, businessID, platform.Actor{}, "billing.invoice_paid", "invoice", inv.ID, map[string]any{
			"number": inv.Number, "kind": inv.Kind, "subject": inv.Subject, "amount": inv.Amount, "paid_until": until})
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "billing_invoice_payments_provider_provider_event_id_key" {
		return nil // the same provider event again, for another invoice: nothing to apply twice
	}
	if err == nil && mismatch != nil {
		return mismatch
	}
	return err
}

// keepUnmatched stores a signed paid notice that cannot be applied, with an audit entry. A repeat of the event
// inserts nothing and audits nothing.
func (s *Service) keepUnmatched(ctx context.Context, q *store.Queries, inv store.BillingInvoice, providerCode string, ev provider.WebhookEvent, reason string) error {
	n, err := q.InsertUnmatchedPayment(ctx, store.InsertUnmatchedPaymentParams{
		ID: uuid.Must(uuid.NewV7()), BusinessID: inv.BusinessID, InvoiceID: inv.ID, Provider: providerCode,
		ProviderEventID: ev.EventID, ProviderRef: ev.ProviderRef, Amount: ev.Amount, InvoiceAmount: inv.Amount,
		Reason: reason, PaidAt: ev.OccurredAt,
	})
	if err != nil {
		return fmt.Errorf("keep unmatched payment: %w", err)
	}
	if n == 0 {
		return nil
	}
	s.opt.Log.Warn("billing payment could not be applied", "reason", reason, "invoice", inv.Number, "amount", ev.Amount)
	return s.audit(ctx, q, inv.BusinessID, platform.Actor{}, "billing.payment_unmatched", "invoice", inv.ID, map[string]any{
		"number": inv.Number, "reason": reason, "amount": ev.Amount, "invoice_amount": inv.Amount, "event": ev.EventID})
}

// grant extends what the invoice bought by one month from the later of now and the end it has now.
func (s *Service) grant(ctx context.Context, tx pgx.Tx, q *store.Queries, inv store.BillingInvoice, now time.Time) (start, until time.Time, err error) {
	switch inv.Kind {
	case api.KindPlan:
		sub, err := q.GetSubscriptionForUpdate(ctx, inv.BusinessID)
		found := !errors.Is(err, pgx.ErrNoRows)
		if err != nil && found {
			return start, until, fmt.Errorf("lock subscription: %w", err)
		}
		start = now
		next := store.UpsertSubscriptionParams{BusinessID: inv.BusinessID, Plan: api.PlanGrow, OutletsBilled: max(inv.Outlets.Int32, 1)}
		if found {
			next.TrialEndsAt, next.TrialUsed = sub.TrialEndsAt, sub.TrialUsed
			if sub.PaidUntil != nil && sub.PaidUntil.After(start) {
				start = *sub.PaidUntil
			}
		}
		until = start.AddDate(0, 1, 0)
		next.PaidUntil = &until
		if err := q.UpsertSubscription(ctx, next); err != nil {
			return start, until, fmt.Errorf("extend subscription: %w", err)
		}
		if err := q.SetBusinessPlan(ctx, store.SetBusinessPlanParams{BusinessID: inv.BusinessID, Plan: api.PlanGrow}); err != nil {
			return start, until, fmt.Errorf("business plan: %w", err)
		}
	case api.KindModule:
		start = now
		cur, err := q.GetModulePaidUntil(ctx, store.GetModulePaidUntilParams{BusinessID: inv.BusinessID, ModuleKey: inv.Subject})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return start, until, fmt.Errorf("module period: %w", err)
		}
		if cur != nil && cur.After(start) {
			start = *cur
		}
		until = start.AddDate(0, 1, 0)
		if _, err := s.modules.ApplyPaid(ctx, tx, inv.BusinessID, inv.Subject, until, platform.Actor{}); err != nil {
			return start, until, err
		}
	default:
		return start, until, fmt.Errorf("billing: unknown invoice kind %q", inv.Kind)
	}
	return start, until, nil
}

// SimulatePay implements api.Service: a signed notification through the same path a provider uses.
func (s *Service) SimulatePay(ctx context.Context, businessID, id uuid.UUID) (api.Invoice, error) {
	mock, ok := s.opt.Provider.(provider.Mock)
	if !s.opt.Simulator || !ok {
		return api.Invoice{}, api.ErrSimulatorOff
	}
	inv, err := s.GetInvoice(ctx, businessID, id)
	if err != nil {
		return api.Invoice{}, err
	}
	if inv.Status != api.InvoiceIssued {
		return api.Invoice{}, api.ErrInvoiceNotOpen
	}
	now := s.now()
	body, err := json.Marshal(provider.MockNotification{
		EventID: "sim-" + uuid.NewString(), ProviderRef: inv.ProviderRef, Status: provider.StatusPaid, Amount: inv.Amount, OccurredAt: now,
	})
	if err != nil {
		return api.Invoice{}, err
	}
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, mock.Sign(body, now))
	if err := s.HandleWebhook(ctx, mock.Code(), h, body); err != nil {
		return api.Invoice{}, err
	}
	return s.GetInvoice(ctx, businessID, id)
}
