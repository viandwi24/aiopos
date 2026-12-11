package payments

// Asking the provider (CORE-38 review 5, 6, 7): a webhook can be lost (a wrong address, a down server, nine failed
// retries), so the server also asks Piti for the state of charges that are still pending, renews QRs that expired
// early, and refreshes sub-merchants whose approval it was never told about. A payment found paid by asking goes through
// the same path as the webhook (apply), idempotently.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
)

// Jobs (registered in cmd/api).
const (
	PollJob                = "payments.poll_pending"
	PollEvery              = time.Minute
	PollTimeout            = 2 * time.Minute
	MerchantRefreshJob     = "payments.refresh_merchants"
	MerchantRefreshEvery   = 30 * time.Minute
	MerchantRefreshTimeout = 5 * time.Minute

	pollAfter          = 60 * time.Second // a charge pending this long without a webhook is asked about
	pollMinGap         = 5 * time.Second  // Piti: POST /check at most once per 5 seconds per payment
	pollBatch          = 20               // per business per pass (Piti's 120 requests a minute are per key)
	pollBusinesses     = 25
	merchantStaleAfter = 30 * time.Minute
	merchantBatch      = 50
)

// pollable says whether a provider code is asked about pending charges (the real ones; the mocks only get webhooks).
func pollable(code string) bool { return code == provider.PitiCode || code == provider.PitiOwnCode }

// checkIntent asks the provider about one pending intent and applies a final answer. It is a no-op (nil) when the
// intent is not pending, was asked about less than pollMinGap ago, or the provider cannot be asked.
func (s *IntentService) checkIntent(ctx context.Context, businessID, id uuid.UUID) error {
	now := s.opt.Now()
	if last, ok := s.checkedAt.Load(id); ok && now.Sub(last.(time.Time)) < pollMinGap {
		return nil
	}
	var r store.PaymentIntent
	var p provider.Provider
	var bindErr error
	if err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		r, err = store.New(tx).GetIntent(ctx, store.GetIntentParams{BusinessID: businessID, ID: id})
		if err != nil {
			return err
		}
		if r.Status == api.IntentPending && r.ProviderRef.Valid && pollable(r.ProviderCode) {
			p, bindErr = s.bind(ctx, tx, businessID, r.ProviderCode)
		}
		return nil
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if p == nil || bindErr != nil {
		return nil
	}
	s.checkedAt.Store(id, now)
	cctx, cancel := context.WithTimeout(ctx, chargeTimeout)
	defer cancel()
	st, err := p.QueryStatus(cctx, r.ProviderRef.String)
	if err != nil {
		s.opt.Log.Warn("payment status check failed", "provider", r.ProviderCode, "intent_id", id, "err", err)
		return nil // asking is best effort: the webhook may still come
	}
	if st != provider.StatusPaid && st != provider.StatusExpired && st != provider.StatusFailed {
		return nil
	}
	ev := provider.WebhookEvent{ProviderRef: r.ProviderRef.String, Status: st, OccurredAt: now.UTC()}
	if st == provider.StatusPaid {
		ev.Amount = r.Amount // the provider books a payment only for the exact amount (docs: otherwise it is held for review)
	}
	return s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		cur, err := store.New(tx).GetIntentForUpdate(ctx, store.GetIntentForUpdateParams{BusinessID: businessID, ID: id})
		if err != nil {
			return err
		}
		if cur.Status != api.IntentPending {
			return nil // a webhook got there first
		}
		return s.apply(ctx, tx, cur, ev)
	})
}

// PollPending is one pass of the job: for every business with a Piti charge pending longer than pollAfter, ask.
func (s *IntentService) PollPending(ctx context.Context) (int, error) {
	var businesses []uuid.UUID
	if err := s.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select scan_pending_intent_businesses($1, $2)`, s.opt.Now().Add(-pollAfter), pollBusinesses)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			businesses = append(businesses, id)
		}
		return rows.Err()
	}); err != nil {
		return 0, fmt.Errorf("pending scan: %w", err)
	}
	n := 0
	var firstErr error
	for _, b := range businesses {
		var ids []uuid.UUID
		if err := s.run.ReadTx(ctx, b, func(ctx context.Context, tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `select id from payment_intents where business_id = $1 and status = 'pending' and provider_ref is not null
				and provider_code in ('piti', 'piti_own') and created_at < $2 and expires_at > $3 order by created_at limit $4`,
				b, s.opt.Now().Add(-pollAfter), s.opt.Now(), pollBatch)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				if err := rows.Scan(&id); err != nil {
					return err
				}
				ids = append(ids, id)
			}
			return rows.Err()
		}); err != nil && firstErr == nil {
			firstErr = err
			continue
		}
		for _, id := range ids {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			n++
			if err := s.checkIntent(ctx, b, id); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("check intent %s: %w", id, err)
			}
		}
	}
	return n, firstErr
}

// RenewQR implements api.Intents.
func (s *IntentService) RenewQR(ctx context.Context, d api.Device, id uuid.UUID) (api.Intent, error) {
	var r store.PaymentIntent
	var p provider.Provider
	if err := s.run.ReadTx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		r, err = store.New(tx).GetIntent(ctx, store.GetIntentParams{BusinessID: d.BusinessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrIntentNotFound
		}
		if err != nil {
			return err
		}
		if r.Status != api.IntentPending || !r.ProviderRef.Valid {
			return api.ErrQRNotRenewable
		}
		if _, ok := s.reg.get(r.ProviderCode).(provider.QRRenewer); !ok {
			return api.ErrQRNotRenewable
		}
		p, err = s.bind(ctx, tx, d.BusinessID, r.ProviderCode)
		return err
	}); err != nil {
		return api.Intent{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, chargeTimeout)
	defer cancel()
	ch, err := p.(provider.QRRenewer).RenewQR(cctx, r.ProviderRef.String)
	if err != nil {
		var pe *provider.PitiError
		if errors.As(err, &pe) && pe.Status == 409 {
			// Not payable any more: the payment may have been paid or expired meanwhile; ask, then say what it is.
			_ = s.checkIntent(ctx, d.BusinessID, id)
			return s.Get(ctx, d, id)
		}
		return api.Intent{}, api.ErrProviderUnavailable.WithDetail("QR belum bisa diperbarui. Coba lagi.")
	}
	var out store.PaymentIntent
	err = s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = store.New(tx).RenewIntentQR(ctx, store.RenewIntentQRParams{QrPayload: textOf(ch.QRPayload), QrExpiresAt: ch.QRExpiresAt, BusinessID: d.BusinessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrQRNotRenewable
		}
		return err
	})
	if err != nil {
		return api.Intent{}, err
	}
	return toIntent(out), nil
}

// RefreshStaleMerchants is the safety net of the merchant.* notifications: sub-merchants that are not final yet and
// were not read for a while are read from Piti (status changes are audited by storeMerchant).
func (s *IntentService) RefreshStaleMerchants(ctx context.Context) (int, error) {
	if _, err := s.platformPiti(); err != nil {
		return 0, nil // no platform key on this server
	}
	var businesses []uuid.UUID
	if err := s.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select business_id from scan_piti_accounts_due($1, $2)`, s.opt.Now().Add(-merchantStaleAfter), merchantBatch)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			businesses = append(businesses, id)
		}
		return rows.Err()
	}); err != nil {
		return 0, fmt.Errorf("merchant scan: %w", err)
	}
	var firstErr error
	for _, b := range businesses {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if _, err := s.RefreshMerchant(ctx, b); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("refresh merchant of %s: %w", b, err)
		}
	}
	return len(businesses), firstErr
}

// merchantBusiness finds the business of a sub-merchant id named by a signed merchant.* notification.
func (s *IntentService) merchantBusiness(ctx context.Context, ref string) (uuid.UUID, bool, error) {
	var id *uuid.UUID
	err := s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select piti_merchant_business($1)`, ref).Scan(&id)
	})
	if err != nil || id == nil {
		return uuid.Nil, false, err
	}
	return *id, true, nil
}

func textOf(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }
