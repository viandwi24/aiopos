package storefront

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/store"
	"pos/api/internal/platform/events"
)

// Events of core/payments (docs/architecture/events.md) the module reacts to: an intent reached an end state.
const (
	EventIntentCaptured = "payment_intent.captured"
	EventIntentClosed   = "payment_intent.closed"
)

type intentEvent struct {
	IntentID       uuid.UUID `json:"intent_id"`
	Status         string    `json:"status"`
	CapturedAmount *int64    `json:"captured_amount"`
}

// handleIntent moves the QRIS order of an intent that was captured (paid and confirmed, shown to the till) or closed
// (cancelled), with no one polling: a buyer who paid and closed the page still reaches the till. A captured amount that
// differs from the order total leaves the order waiting; the money is an orphan payment. Idempotent, and a no-op for an
// intent that is not a storefront order's (the cashier's own QRIS).
func handleIntent(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p intentEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.IntentID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa intent_id", ev.Type, ev.ID)
	}
	q := store.New(tx)
	o, err := q.AwaitingByIntent(ctx, store.AwaitingByIntentParams{BusinessID: ev.BusinessID, IntentID: uuid.NullUUID{UUID: p.IntentID, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if o.Status != api.StatusAwaitingPayment || o.PaymentStatus != api.PaymentAwaiting {
		return nil
	}
	if ev.Type == EventIntentCaptured {
		if p.CapturedAmount == nil || *p.CapturedAmount != o.Total {
			return nil
		}
		return markPaid(ctx, q, ev.BusinessID, o.ID)
	}
	return markFailed(ctx, q, ev.BusinessID, o.ID, "Pembayaran QRIS tidak selesai.")
}
