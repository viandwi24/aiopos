package accounting

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/accounting/store"
	"pos/api/internal/platform/events"
)

// Events this module reads (docs/architecture/events.md section 3). The last two are announced by the
// purchasing module (MOD-07); the module has nothing to do with them until that module exists.
const (
	evOrderPaid         = "order.paid"
	evOrderVoided       = "order.voided"
	evPaymentCaptured   = "payment.captured"
	evRefundCreated     = "refund.created"
	evCashMovement      = "cash.movement_recorded"
	evShiftClosed       = "shift.closed"
	evKasbonPaid        = "receivable.payment_received"
	evKasbonWrittenOff  = "receivable.written_off"
	evPurchaseReceived  = "purchase.received"
	evSupplierPaymentOK = "supplier_payment.created"
	evPurchaseReturn    = "purchase_return.sent"
)

var eventTypes = []string{evOrderPaid, evOrderVoided, evPaymentCaptured, evRefundCreated, evCashMovement, evShiftClosed,
	evKasbonPaid, evKasbonWrittenOff, evPurchaseReceived, evSupplierPaymentOK, evPurchaseReturn}

// SubscriptionName is stored with each delivery: never rename it.
const SubscriptionName = "journal"

// ids are the keys an event may carry for the row it is about; each type uses its own.
type ids struct {
	OrderID      uuid.UUID `json:"order_id"`
	PaymentID    uuid.UUID `json:"payment_id"`
	RefundID     uuid.UUID `json:"refund_id"`
	MovementID   uuid.UUID `json:"movement_id"`
	ShiftID      uuid.UUID `json:"shift_id"`
	ReceivableID uuid.UUID `json:"receivable_id"`
	ReceiptID    uuid.UUID `json:"receipt_id"`
	ReturnID     uuid.UUID `json:"return_id"`
	ID           uuid.UUID `json:"id"`
}

// handle runs in its own transaction with the delivery row (events.md section 2). Everything it writes
// is keyed by its source, so a redelivery writes nothing. One subscription takes all the events, so the
// dispatcher keeps their order: a sale before its refund.
func handle(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p ids
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return fmt.Errorf("accounting: payload of %s %s: %w", ev.Type, ev.ID, err)
	}
	q := store.New(tx)
	b, err := setup(ctx, q, ev.BusinessID, ev.OccurredAt)
	if err != nil {
		return err
	}
	_, err = apply(ctx, q, ev.BusinessID, b, ev.Type, p, ev)
	return err
}

// apply routes one event to its posting rule.
func apply(ctx context.Context, q *store.Queries, businessID uuid.UUID, b *books, typ string, p ids, ev events.Event) (bool, error) {
	switch typ {
	case evOrderPaid:
		return journalOrder(ctx, q, businessID, b, p.OrderID)
	case evOrderVoided:
		return voidOrder(ctx, q, businessID, p.OrderID, ev.OccurredAt)
	case evPaymentCaptured:
		return journalLatePayment(ctx, q, businessID, b, p.PaymentID)
	case evRefundCreated:
		return journalRefund(ctx, q, businessID, b, p.RefundID)
	case evCashMovement:
		return journalCash(ctx, q, businessID, b, p.MovementID)
	case evShiftClosed:
		return journalShift(ctx, q, businessID, b, p.ShiftID)
	case evKasbonPaid:
		return journalReceivablePayment(ctx, q, businessID, b, p.PaymentID)
	case evKasbonWrittenOff:
		return journalWriteOff(ctx, q, businessID, b, p.ReceivableID)
	case evPurchaseReceived:
		return journalReceipt(ctx, q, businessID, b, firstID(p.ReceiptID, p.ID))
	case evSupplierPaymentOK:
		return journalSupplierPayment(ctx, q, businessID, b, firstID(p.PaymentID, p.ID))
	case evPurchaseReturn:
		return journalPurchaseReturn(ctx, q, businessID, b, firstID(p.ReturnID, p.ID))
	}
	return false, nil
}

func firstID(a, b uuid.UUID) uuid.UUID {
	if a != uuid.Nil {
		return a
	}
	return b
}
