package payments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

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

	var inboxID int64
	err := s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		id, err := q.InsertInbox(ctx, store.InsertInboxParams{
			ProviderCode: providerCode, ProviderEventID: ev.EventID, SignatureValid: true, Payload: body,
		})
		if err == nil {
			inboxID = id
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		prev, err := q.GetInboxByEvent(ctx, store.GetInboxByEventParams{ProviderCode: providerCode, ProviderEventID: ev.EventID})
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

	var target store.LookupIntentByProviderRefRow
	err = s.run.LookupTx(ctx, tenant.Lookup{PaymentProvider: providerCode, PaymentProviderRef: ev.ProviderRef}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		target, err = store.New(tx).LookupIntentByProviderRef(ctx, store.LookupIntentByProviderRefParams{
			ProviderCode: providerCode, ProviderRef: pgtype.Text{String: ev.ProviderRef, Valid: true},
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// The notification may beat our own record of the charge (provider_ref is stored after the
		// provider answers). Leave the inbox row unprocessed and answer 503: the provider retries,
		// and the retry of the same event id is applied from that row.
		s.opt.Log.Warn("payment webhook for an unknown charge, asking for a retry", "provider", providerCode)
		return api.ErrProviderUnavailable.WithDetail("Tagihan belum dikenal, kirim ulang nanti.")
	}
	if err != nil {
		return fmt.Errorf("webhook lookup: %w", err)
	}

	return s.run.Tx(ctx, target.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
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
	var r store.PaymentIntent
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		r, err = store.New(tx).GetIntent(ctx, store.GetIntentParams{BusinessID: businessID, ID: intentID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrIntentNotFound
		}
		return err
	})
	if err != nil {
		return api.Intent{}, err
	}
	sim, ok := s.reg.get(r.ProviderCode).(provider.Simulable)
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
	if err := s.HandleWebhook(ctx, r.ProviderCode, h, body); err != nil {
		return api.Intent{}, err
	}
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		r, err = store.New(tx).GetIntent(ctx, store.GetIntentParams{BusinessID: businessID, ID: intentID})
		return err
	})
	return toIntent(r), err
}
