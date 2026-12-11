// Making the charge of an intent, with the fallback rules of docs/architecture/payments.md section 6.

package payments

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
)

// runCharge asks the candidates in order for the charge of a pending intent that has none yet. The
// intent keeps its id; only its provider_code moves, and only while no charge exists, so at most one
// provider ever holds a payable charge for it. A candidate after the first is tried only when the
// attempt before it surely made no charge, or (fallbackOn failure_or_timeout) was cancelled for certain.
// On success the returned row carries provider_ref; otherwise the intent is closed failed and the
// error is api.ErrProviderUnavailable.
func (s *IntentService) runCharge(ctx context.Context, row store.PaymentIntent, cands []candidate, fallbackOn string) (store.PaymentIntent, error) {
	biz := row.BusinessID
	var unknownRef string // the derived reference of the last unanswered attempt, kept on the failed intent
	for i, c := range cands {
		if !c.usable() {
			if err := s.inTx(ctx, biz, func(q *store.Queries) error {
				return recordAttempt(ctx, q, biz, row.ID, c, api.AttemptFailed, "penyedia tidak terdaftar atau tidak mendukung QRIS")
			}); err != nil {
				return row, err
			}
			continue
		}
		if c.code != row.ProviderCode {
			moved, done, err := s.switchProvider(ctx, row, c.code)
			if err != nil || done {
				return moved, err
			}
			row = moved
		}
		cctx, cancel := context.WithTimeout(ctx, chargeTimeout)
		ch, cerr := c.p.CreateCharge(cctx, provider.ChargeRequest{IntentID: row.ID, Amount: row.Amount, ExpiresAt: row.ExpiresAt})
		cancel()
		if cerr == nil {
			return s.storeCharge(ctx, row, c, ch)
		}
		s.opt.Log.Warn("payment provider charge failed", "provider", c.code, "intent_id", row.ID, "err", cerr)
		s.suspendOnRefusal(ctx, biz, c.code, cerr)

		outcome, detail, canFall := api.AttemptFailed, "ditolak atau tidak terjangkau", provider.Classify(cerr) == provider.OutcomeFailed
		if !canFall {
			outcome, detail = api.AttemptUnknown, "tidak ada jawaban pasti; mungkin sudah ada tagihan"
			unknownRef = ""
			if rd, ok := c.p.(provider.RefDeriver); ok {
				unknownRef = rd.ChargeRef(row.ID)
			}
			if fallbackOn == api.FallbackOnTimeout && nextUsable(cands, i) && s.cancelSure(ctx, c, row) {
				outcome, detail, canFall = api.AttemptUnknownCancelled, "tidak ada jawaban pasti; tagihan dibatalkan dengan pasti", true
				unknownRef = ""
			}
		}
		if err := s.inTx(ctx, biz, func(q *store.Queries) error {
			return recordAttempt(ctx, q, biz, row.ID, c, outcome, detail)
		}); err != nil {
			return row, err
		}
		if !canFall {
			break
		}
	}
	return s.failIntent(ctx, row, unknownRef)
}

func nextUsable(cands []candidate, i int) bool {
	for _, c := range cands[i+1:] {
		if c.usable() {
			return true
		}
	}
	return false
}

// timeoutFallbackSafe is the adapter contract of the fallback after a timeout: it names the charge from our
// intent id, can cancel, and promises that a cancel leaves a tombstone against a create still in flight.
func timeoutFallbackSafe(p provider.Provider) bool {
	if p == nil {
		return false
	}
	_, ok := p.(provider.RefDeriver)
	c := p.Capabilities()
	return ok && c.Cancel && c.CancelTombstone
}

// cancelSure reports whether the charge of an unanswered attempt is surely gone: the adapter meets
// timeoutFallbackSafe and the provider confirmed the cancel. Any error, "not found" included, is unknown.
func (s *IntentService) cancelSure(ctx context.Context, c candidate, row store.PaymentIntent) bool {
	if !timeoutFallbackSafe(c.p) {
		return false
	}
	rd := c.p.(provider.RefDeriver)
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chargeTimeout)
	defer cancel()
	if err := c.p.CancelCharge(cctx, rd.ChargeRef(row.ID)); err != nil {
		s.opt.Log.Warn("payment provider cancel after timeout failed", "provider", c.code, "intent_id", row.ID, "err", err)
		return false
	}
	return true
}

func (s *IntentService) inTx(ctx context.Context, biz uuid.UUID, fn func(q *store.Queries) error) error {
	return s.run.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error { return fn(store.New(tx)) })
}

// switchProvider moves the intent to the next provider. done is true when someone else already stored a
// charge or closed the intent (a concurrent resend): the returned row is final then.
func (s *IntentService) switchProvider(ctx context.Context, row store.PaymentIntent, code string) (store.PaymentIntent, bool, error) {
	out, done := row, false
	err := s.run.Tx(ctx, row.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		r, err := q.SwitchIntentProvider(ctx, store.SwitchIntentProviderParams{ProviderCode: code, BusinessID: row.BusinessID, ID: row.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			done = true
			out, err = q.GetIntent(ctx, store.GetIntentParams{BusinessID: row.BusinessID, ID: row.ID})
			return err
		}
		if err != nil {
			return fmt.Errorf("switch intent provider: %w", err)
		}
		out = r
		return nil
	})
	return out, done, err
}

// storeCharge saves the provider's answer. It only lands while the intent still belongs to that provider
// and has no charge: a concurrent resend that stored a charge first wins, and one that moved the intent to
// another provider makes this charge a stray, which is cancelled (best effort) and noted.
func (s *IntentService) storeCharge(ctx context.Context, row store.PaymentIntent, c candidate, ch provider.Charge) (store.PaymentIntent, error) {
	out, stray := row, false
	err := s.run.Tx(ctx, row.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		r, err := q.SetIntentCharge(ctx, store.SetIntentChargeParams{
			ProviderRef: pgtype.Text{String: ch.ProviderRef, Valid: true}, QrPayload: pgtype.Text{String: ch.QRPayload, Valid: true},
			QrExpiresAt: ch.QRExpiresAt, BusinessID: row.BusinessID, ID: row.ID, ProviderCode: c.code,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			r, err = q.GetIntent(ctx, store.GetIntentParams{BusinessID: row.BusinessID, ID: row.ID})
			// The same charge stored by the caller we raced is not a stray (a deriving adapter names it alike).
			if err == nil && !(r.ProviderCode == c.code && r.ProviderRef.Valid && r.ProviderRef.String == ch.ProviderRef) {
				stray = true
				err = recordAttempt(ctx, q, row.BusinessID, row.ID, c, api.AttemptFailed, "tagihan kalah balapan; dibatalkan")
			}
		} else if err == nil {
			err = recordAttempt(ctx, q, row.BusinessID, row.ID, c, api.AttemptCharged, "")
		}
		if err != nil {
			return fmt.Errorf("store charge: %w", err)
		}
		out = r
		return nil
	})
	if err == nil && stray && c.p.Capabilities().Cancel {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), chargeTimeout)
		defer cancel()
		if cerr := c.p.CancelCharge(cctx, ch.ProviderRef); cerr != nil {
			s.opt.Log.Warn("cancel of a stray payment charge failed", "provider", c.code, "intent_id", row.ID, "err", cerr)
		}
	}
	return out, err
}

// failIntent closes the intent as failed after every candidate failed. unknownRef is the derived reference
// of a charge that may exist (the last attempt got no answer): it is kept on the intent so that money
// arriving later maps to it and becomes an orphan payment (late capture), not a stranger in reconciliation.
func (s *IntentService) failIntent(ctx context.Context, row store.PaymentIntent, unknownRef string) (store.PaymentIntent, error) {
	out := row
	err := s.run.Tx(ctx, row.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if unknownRef != "" {
			if _, err := q.SetIntentCharge(ctx, store.SetIntentChargeParams{
				ProviderRef: pgtype.Text{String: unknownRef, Valid: true}, BusinessID: row.BusinessID, ID: row.ID, ProviderCode: row.ProviderCode,
			}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("keep unanswered charge reference: %w", err)
			}
		}
		r, err := q.CloseIntent(ctx, store.CloseIntentParams{Status: api.IntentFailed, BusinessID: row.BusinessID, ID: row.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out = r
		return notify(ctx, tx, r)
	})
	if err != nil {
		return out, err
	}
	return out, api.ErrProviderUnavailable.WithDetail("Penyedia QRIS tidak menjawab. Coba lagi atau pakai metode lain.")
}

// suspendOnRefusal marks the account suspended at once when Piti says it is: 403 account_suspended (docs error
// table, https://pay.piti.id/openapi.yaml). Idempotent: an account already suspended is left alone and not audited
// again, so a burst of failing sales writes one row. Best effort: a failure here never changes the charge outcome.
func (s *IntentService) suspendOnRefusal(ctx context.Context, biz uuid.UUID, code string, cerr error) {
	var pe *provider.PitiError
	if code != provider.PitiCode && code != provider.PitiOwnCode || !errors.As(cerr, &pe) || pe.Status != 403 || pe.Code != "account_suspended" {
		return
	}
	err := s.run.Tx(context.WithoutCancel(ctx), biz, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		a, err := q.GetAccountForUpdate(ctx, store.GetAccountForUpdateParams{BusinessID: biz, ProviderCode: code})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && a.Status == api.AccountSuspended {
			return nil
		}
		if err != nil {
			return err
		}
		if err := q.SetAccountStatus(ctx, store.SetAccountStatusParams{Status: api.AccountSuspended, BusinessID: biz, ProviderCode: code}); err != nil {
			return err
		}
		return s.auditAccount(ctx, q, biz, api.Actor{}, api.AuditPitiMerchantStatus, a.ID, map[string]any{
			"reason": "charge_refused_account_suspended", "provider": code, "was_account_status": a.Status, "account_status": api.AccountSuspended})
	})
	if err != nil {
		s.opt.Log.Warn("could not mark the account suspended", "provider", code, "err", err)
	}
}
