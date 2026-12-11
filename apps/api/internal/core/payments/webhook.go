package payments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

func (s *IntentService) HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error {
	p := s.reg.get(providerCode)
	if p == nil {
		return api.ErrProviderUnknown
	}
	return s.handleWebhook(ctx, p, providerCode, webhookScope{}, h, body)
}

// webhookScope narrows who a notification may be about. The zero value is the shared address of a provider:
// the business is found through the charge the notification names. An own-keys address names the account, so
// the charge must belong to that account's business, and its event ids are kept apart from other accounts'.
type webhookScope struct {
	AccountID  uuid.UUID
	BusinessID uuid.UUID
}

func (s *IntentService) handleWebhook(ctx context.Context, p provider.Provider, providerCode string, scope webhookScope, h http.Header, body []byte) error {
	ev, perr := p.ParseWebhook(h, body)
	if perr != nil {
		// A bad signature leaves no row and no body: anyone can send one, so storing it would let
		// strangers grow the inbox. A signed body we cannot read is kept as metadata only.
		valid := !errors.Is(perr, provider.ErrSignature)
		if valid {
			sum := sha256.Sum256(body)
			payload, _ := json.Marshal(map[string]any{"unparsed_sha256": hex.EncodeToString(sum[:]), "bytes": len(body)})
			id, _ := uuid.NewV7()
			msg := perr.Error()
			if ierr := s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				_, err := store.New(tx).InsertInbox(ctx, store.InsertInboxParams{
					ProviderCode: providerCode, ProviderEventID: "rejected:" + id.String(), SignatureValid: true,
					Payload: payload, Error: pgtype.Text{String: truncate(msg, 300), Valid: true},
				})
				return err
			}); ierr != nil {
				return fmt.Errorf("store rejected webhook: %w", ierr)
			}
		}
		s.opt.Log.Warn("payment webhook rejected", "provider", providerCode, "signature_valid", valid, "err", perr)
		if !valid {
			return api.ErrInvalidSignature
		}
		return apperr.ErrBadRequest.WithDetail("Notifikasi tidak dikenali.")
	}

	// An own-keys account signs with its own secret, so its event ids are only unique within the account: a
	// stranger must not be able to take an id of another account.
	inboxKey := ev.EventID
	if scope.AccountID != uuid.Nil {
		inboxKey = scope.AccountID.String() + ":" + ev.EventID
	}
	var inboxID int64
	err := s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		id, err := q.InsertInbox(ctx, store.InsertInboxParams{
			ProviderCode: providerCode, ProviderEventID: inboxKey, SignatureValid: true, Payload: body,
		})
		if err == nil {
			inboxID = id
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		prev, err := q.GetInboxByEvent(ctx, store.GetInboxByEventParams{ProviderCode: providerCode, ProviderEventID: inboxKey})
		if err != nil {
			return err
		}
		if prev.ProcessedAt == nil {
			inboxID = prev.ID // stored before but not applied (a crash): apply now, idempotently
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("webhook inbox: %w", err)
	}
	if inboxID == 0 {
		return nil // duplicate, already applied
	}
	if ev.Ignored {
		// A merchant.* notification only says which sub-merchant changed: read it from Piti (best effort; the periodic
		// refresh is the safety net). The business is found from our own row, never from the body.
		if ev.MerchantEvent != "" && providerCode == provider.PitiCode {
			if b, ok, err := s.merchantBusiness(ctx, ev.MerchantEvent); err != nil {
				s.opt.Log.Warn("merchant event: lookup failed", "err", err)
			} else if ok {
				if _, err := s.RefreshMerchant(context.WithoutCancel(ctx), b); err != nil {
					s.opt.Log.Warn("merchant event: refresh failed", "business_id", b, "err", err)
				}
			}
		}
		// Verified, but not about a QRIS charge (a refund result, a test): stored, nothing to apply.
		return s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return store.New(tx).FinishInbox(ctx, store.FinishInboxParams{ID: inboxID})
		})
	}

	var target store.LookupIntentByProviderRefRow
	err = s.run.LookupTx(ctx, tenant.Lookup{PaymentProvider: providerCode, PaymentProviderRef: ev.ProviderRef}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		target, err = store.New(tx).LookupIntentByProviderRef(ctx, store.LookupIntentByProviderRefParams{
			ProviderCode: providerCode, ProviderRef: pgtype.Text{String: ev.ProviderRef, Valid: true},
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// No intent carries this charge. It may be our own record that is late (provider_ref is stored after the
		// provider answers, or the answer to our create was lost): the order reference of the charge is our intent id.
		if adopted, aerr := s.adoptByReference(ctx, providerCode, scope, inboxID, ev); aerr != nil {
			return aerr
		} else if adopted {
			return nil
		}
		// Not ours, or not yet: let the provider retry for a while, then stop asking. The event stays in the inbox
		// (unprocessed, with the reason) for reconciliation; it never pays anything on its own.
		if !ev.OccurredAt.IsZero() && s.opt.Now().Sub(ev.OccurredAt) > unknownChargeGrace {
			s.opt.Log.Warn("payment webhook for an unknown charge, giving up", "provider", providerCode)
			return s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				return store.New(tx).FinishInbox(ctx, store.FinishInboxParams{ID: inboxID, Error: pgtype.Text{String: "tagihan tidak dikenal", Valid: true}})
			})
		}
		s.opt.Log.Warn("payment webhook for an unknown charge, asking for a retry", "provider", providerCode)
		return api.ErrProviderUnavailable.WithDetail("Tagihan belum dikenal, kirim ulang nanti.")
	}
	if err != nil {
		return fmt.Errorf("webhook lookup: %w", err)
	}

	return s.run.Tx(ctx, target.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		// The charge must belong to who the notification is for: the business of an own-keys address, and the
		// sub-merchant the provider names. A mismatch is stored with its reason and applied to nobody.
		if reason := s.webhookMismatch(ctx, q, providerCode, scope, target.BusinessID, ev); reason != "" {
			s.opt.Log.Warn("payment webhook does not match its account", "provider", providerCode, "reason", reason)
			return q.FinishInbox(ctx, store.FinishInboxParams{ID: inboxID, Error: pgtype.Text{String: reason, Valid: true}})
		}
		r, err := q.GetIntentForUpdate(ctx, store.GetIntentForUpdateParams{BusinessID: target.BusinessID, ID: target.ID})
		if err != nil {
			return fmt.Errorf("webhook intent: %w", err)
		}
		if err := s.apply(ctx, tx, r, ev); err != nil {
			return err
		}
		return q.FinishInbox(ctx, store.FinishInboxParams{
			ID: inboxID, BusinessID: uuid.NullUUID{UUID: target.BusinessID, Valid: true}, IntentID: uuid.NullUUID{UUID: target.ID, Valid: true},
		})
	})
}

func (s *IntentService) apply(ctx context.Context, tx pgx.Tx, r store.PaymentIntent, ev provider.WebhookEvent) error {
	q := store.New(tx)
	switch ev.Status {
	case provider.StatusPaid:
		at := ev.OccurredAt
		nr, err := q.CaptureIntent(ctx, store.CaptureIntentParams{
			CapturedAmount: pgtype.Int8{Int64: ev.Amount, Valid: true}, CapturedAt: &at, BusinessID: r.BusinessID, ID: r.ID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // already captured
		}
		if err != nil {
			return fmt.Errorf("capture intent %s: %w", r.ID, err)
		}
		if nr.LateCapture || nr.CapturedAmount.Int64 != nr.Amount {
			reason := api.OrphanAmountMismatch
			if nr.LateCapture {
				reason = api.OrphanPaidAfterClose
			}
			ev, err := events.New("payment.orphaned", nr.BusinessID, map[string]any{
				"intent_id": nr.ID, "amount": nr.CapturedAmount.Int64, "requested_amount": nr.Amount,
				"reason": reason, "provider_code": nr.ProviderCode,
			})
			if err != nil {
				return err
			}
			ev.OutletID, ev.DeviceID = uuid.NullUUID{UUID: nr.OutletID, Valid: true}, uuid.NullUUID{UUID: nr.DeviceID, Valid: true}
			if err := events.Publish(ctx, tx, ev); err != nil {
				return err
			}
		}
		return notify(ctx, tx, nr)
	case provider.StatusFailed, provider.StatusExpired:
		status := api.IntentFailed
		if ev.Status == provider.StatusExpired {
			status = api.IntentExpired
		}
		nr, err := q.CloseIntent(ctx, store.CloseIntentParams{Status: status, BusinessID: r.BusinessID, ID: r.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // not pending any more
		}
		if err != nil {
			return err
		}
		return notify(ctx, tx, nr)
	}
	return nil
}

func (s *IntentService) Simulate(ctx context.Context, businessID, intentID uuid.UUID, outcome string, amount *int64) (api.Intent, error) {
	return s.SimulateWithFee(ctx, businessID, intentID, outcome, amount, nil)
}

// SimulateWithFee implements api.Intents: the provider of the intent (a mock) signs the notification.
func (s *IntentService) SimulateWithFee(ctx context.Context, businessID, intentID uuid.UUID, outcome string, amount, fee *int64) (api.Intent, error) {
	if !s.opt.Simulator {
		return api.Intent{}, api.ErrSimulatorOff
	}
	var status provider.Status
	switch outcome {
	case "paid":
		status = provider.StatusPaid
	case "failed":
		status = provider.StatusFailed
	case "expired":
		status = provider.StatusExpired
	default:
		return api.Intent{}, apperr.ErrValidation.WithField("outcome", "invalid", "outcome: paid, failed atau expired.")
	}
	var (
		r       store.PaymentIntent
		target  provider.Provider
		account uuid.UUID // the own-keys account whose address the notification goes to (zero: the shared address)
	)
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		r, err = store.New(tx).GetIntent(ctx, store.GetIntentParams{BusinessID: businessID, ID: intentID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrIntentNotFound
		}
		if err != nil {
			return err
		}
		// An account-bound provider signs as the business's account (its merchant, its own secret).
		if _, bindable := s.reg.get(r.ProviderCode).(provider.AccountBound); bindable {
			if target, err = s.bind(ctx, tx, businessID, r.ProviderCode); err != nil {
				return err
			}
			if r.ProviderCode == provider.PitiOwnCode {
				acct, err := store.New(tx).GetAccount(ctx, store.GetAccountParams{BusinessID: businessID, ProviderCode: r.ProviderCode})
				if err != nil {
					return err
				}
				account = acct.ID
			}
			return nil
		}
		target = s.reg.get(r.ProviderCode)
		return nil
	})
	if err != nil {
		return api.Intent{}, err
	}
	sim, ok := target.(provider.Simulable)
	if !ok || !r.ProviderRef.Valid {
		return api.Intent{}, api.ErrIntentNotFound.WithDetail("Tagihan ini bukan tagihan mock yang sudah dibuat.")
	}
	ev := provider.SimulatedEvent{EventID: uuid.Must(uuid.NewV7()).String(), ProviderRef: r.ProviderRef.String, Status: status,
		OccurredAt: s.opt.Now().UTC(), SignedAt: s.opt.Now()}
	if status == provider.StatusPaid {
		ev.Amount = r.Amount
		if amount != nil {
			ev.Amount = *amount
		}
		if fee != nil {
			if *fee < 0 || *fee > ev.Amount {
				return api.Intent{}, apperr.ErrValidation.WithField("fee", "out_of_range", "Biaya harus antara 0 dan nominal.")
			}
			ev.Fee = *fee
		}
	}
	h, body, err := sim.SimulateNotification(ev)
	if err != nil {
		return api.Intent{}, err
	}
	if account != uuid.Nil {
		err = s.handleWebhook(ctx, target, r.ProviderCode, webhookScope{AccountID: account, BusinessID: businessID}, h, body)
	} else {
		err = s.HandleWebhook(ctx, r.ProviderCode, h, body)
	}
	if err != nil {
		return api.Intent{}, err
	}
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		r, err = store.New(tx).GetIntent(ctx, store.GetIntentParams{BusinessID: businessID, ID: intentID})
		return err
	})
	return toIntent(r), err
}

// webhookMismatch says why a verified notification must not be applied to the business that owns its charge ("" when it
// may be). Defence in depth: the signature already proves who sent it.
func (s *IntentService) webhookMismatch(ctx context.Context, q *store.Queries, providerCode string, scope webhookScope, business uuid.UUID, ev provider.WebhookEvent) string {
	if scope.BusinessID != uuid.Nil && scope.BusinessID != business {
		return "charge belongs to another business than the account"
	}
	if providerCode == provider.PitiCode && ev.MerchantID == "" {
		return "event without the sub-merchant it is for" // the platform address serves every business: the body must name one
	}
	if ev.MerchantID == "" {
		return ""
	}
	acct, err := q.GetAccount(ctx, store.GetAccountParams{BusinessID: business, ProviderCode: providerCode})
	if err != nil || !acct.MerchantRef.Valid {
		if providerCode == provider.PitiCode {
			return "no sub-merchant on file for the business of this charge"
		}
		return "" // an own-keys account has no sub-merchant: nothing to compare
	}
	if acct.MerchantRef.String != ev.MerchantID {
		return "charge belongs to another sub-merchant"
	}
	return ""
}

// unknownChargeGrace is how old a notification for a charge we do not know may be before the server stops asking the
// provider to retry (Piti retries nine times over a day): the notification may beat our own record by seconds, not by hours.
const unknownChargeGrace = 30 * time.Minute

// adoptByReference finds the intent a notification is for by the order reference of the charge (our intent id), in the
// business the account or the sub-merchant belongs to, stores the charge on it, and applies the notification. A charge
// that is already stored under another reference, or an intent of another provider, is a mismatch.
func (s *IntentService) adoptByReference(ctx context.Context, providerCode string, scope webhookScope, inboxID int64, ev provider.WebhookEvent) (bool, error) {
	intentID, err := uuid.Parse(ev.Reference)
	if err != nil || ev.ProviderRef == "" {
		return false, nil
	}
	business := scope.BusinessID
	if business == uuid.Nil {
		if ev.MerchantID == "" {
			return false, nil
		}
		b, ok, err := s.merchantBusiness(ctx, ev.MerchantID)
		if err != nil || !ok {
			return false, err
		}
		business = b
	}
	done := false
	err = s.run.Tx(ctx, business, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		r, err := q.GetIntentForUpdate(ctx, store.GetIntentForUpdateParams{BusinessID: business, ID: intentID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if r.ProviderCode != providerCode || (r.ProviderRef.Valid && r.ProviderRef.String != ev.ProviderRef) {
			return nil
		}
		if !r.ProviderRef.Valid {
			if _, err := q.SetIntentCharge(ctx, store.SetIntentChargeParams{ProviderRef: pgtype.Text{String: ev.ProviderRef, Valid: true},
				BusinessID: business, ID: r.ID, ProviderCode: providerCode}); err != nil {
				return err
			}
		}
		if err := s.apply(ctx, tx, r, ev); err != nil {
			return err
		}
		done = true
		return q.FinishInbox(ctx, store.FinishInboxParams{ID: inboxID, BusinessID: uuid.NullUUID{UUID: business, Valid: true}, IntentID: uuid.NullUUID{UUID: r.ID, Valid: true}})
	})
	return done, err
}
