package fnbqrorder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/modules/fnbqrorder/store"
	"pos/api/internal/platform/events"
)

// Events of core/payments (docs/architecture/events.md) the module reacts to: an intent reached an end state.
const (
	EventIntentCaptured = "payment_intent.captured"
	EventIntentClosed   = "payment_intent.closed"
)

// handleIntent shows a pay-now request to the till as soon as its charge was captured for exactly the total, or ends it
// when the intent closed unpaid, with no one polling: a guest who paid and closed the phone still reaches the till.
// A captured amount that differs leaves the request waiting (the money is an orphan payment). Idempotent, and a no-op for
// an intent that is not a request's (the cashier's own QRIS).
func handleIntent(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		IntentID       uuid.UUID `json:"intent_id"`
		CapturedAmount *int64    `json:"captured_amount"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.IntentID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa intent_id", ev.Type, ev.ID)
	}
	q := store.New(tx)
	o, err := q.QrOrderByIntent(ctx, store.QrOrderByIntentParams{BusinessID: ev.BusinessID, IntentID: uuid.NullUUID{UUID: p.IntentID, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if o.Status != "pending" || o.PaymentStatus != api.PaymentAwaiting {
		return nil
	}
	if ev.Type == EventIntentCaptured {
		if p.CapturedAmount == nil || !o.Total.Valid || *p.CapturedAmount != o.Total.Int64 {
			return nil
		}
		n, err := q.MarkQrPaid(ctx, store.MarkQrPaidParams{BusinessID: ev.BusinessID, ID: o.ID})
		if err != nil || n == 0 {
			return err
		}
		return q.InsertChangeLog(ctx, store.InsertChangeLogParams{
			BusinessID: ev.BusinessID, OutletID: nullUUID(o.OutletID), Entity: api.EntityOrder, EntityID: o.ID, Op: "upsert",
		})
	}
	_, err = q.FailQrPayment(ctx, store.FailQrPaymentParams{BusinessID: ev.BusinessID, ID: o.ID, Reason: text("Pembayaran QRIS tidak selesai. Pesan lagi atau bayar di kasir.")})
	return err
}
