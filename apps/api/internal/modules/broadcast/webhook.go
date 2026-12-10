package broadcast

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/broadcast/api"
	"pos/api/internal/modules/broadcast/provider"
	"pos/api/internal/modules/broadcast/store"
)

// HandleWebhook implements api.Service: signature first (a bad one leaves nothing), then the message reference. The
// business comes from the recipient the reference belongs to, never from the body. A resend or a notification
// that would move a status backwards is answered like the first time and changes nothing.
func (s *Service) HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error {
	p := s.opt.Provider
	if p == nil || p.Code() != providerCode {
		return api.ErrWebhookOff
	}
	ev, err := p.ParseWebhook(h, body)
	switch {
	case errors.Is(err, provider.ErrSignature):
		return api.ErrSignature
	case err != nil:
		return api.ErrInvalid.WithDetail("Notifikasi tidak dapat dibaca.")
	}
	var businessID, recipientID uuid.UUID
	err = s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select business_id, recipient_id from broadcast_recipient_lookup($1)`, ev.ProviderRef).Scan(&businessID, &recipientID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.ErrUnknownMsg
	}
	if err != nil {
		return fmt.Errorf("broadcast recipient lookup: %w", err)
	}
	err = s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		switch ev.Type {
		case provider.EventStop:
			rec, err := q.GetRecipient(ctx, store.GetRecipientParams{BusinessID: businessID, ID: recipientID})
			if err != nil {
				return fmt.Errorf("get recipient: %w", err)
			}
			return s.changeConsent(ctx, q, businessID, rec.CustomerID, api.ActionOptOut, api.SourceStopReply, api.Actor{})
		case provider.EventDelivered, provider.EventRead, provider.EventFailed:
			at := ev.OccurredAt
			_, err := q.AdvanceRecipient(ctx, store.AdvanceRecipientParams{
				BusinessID: businessID, ID: recipientID, Status: ev.Type, At: at, ErrorCode: pgText(ev.ErrorCode),
			})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // a repeat, or a status that would go backwards
			}
			return err
		}
		return nil
	})
	if isCode(err, api.ErrNotActive.Code()) {
		return api.ErrUnknownMsg // a module that is off looks like an unknown message to the provider
	}
	return err
}

// Simulate implements api.Service: the admin simulator signs a mock notification and feeds it through the same
// path as a real webhook, so the signature and the status rules are exercised.
func (s *Service) Simulate(ctx context.Context, businessID, recipientID uuid.UUID, eventType string) error {
	signer, ok := s.opt.Provider.(interface {
		Sign(body []byte, t time.Time) string
	})
	if !ok {
		return api.ErrProviderOff
	}
	switch eventType {
	case provider.EventDelivered, provider.EventRead, provider.EventFailed, provider.EventStop:
	default:
		return invalid("type", "Jenis peristiwa harus delivered, read, failed, atau stop.")
	}
	var ref string
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		rec, err := q.GetRecipient(ctx, store.GetRecipientParams{BusinessID: businessID, ID: recipientID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Penerima tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		if !rec.ProviderRef.Valid {
			return invalid("recipient_id", "Pesan ini belum dikirim, jadi belum ada yang bisa disimulasikan.")
		}
		ref = rec.ProviderRef.String
		return nil
	})
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	n := provider.MockNotification{EventID: id.String(), Type: eventType, ProviderRef: ref, OccurredAt: s.now()}
	if eventType == provider.EventFailed {
		n.ErrorCode = "simulated_failure"
	}
	body, err := json.Marshal(n)
	if err != nil {
		return err
	}
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, signer.Sign(body, s.now()))
	return s.HandleWebhook(ctx, s.opt.Provider.Code(), h, body)
}
