package api

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/customers/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
)

// What core/sales calls while it applies order.complete, inside the same transaction: the credit of
// a customer, and opening the kasbon of a sale. The rules on top (who may, limit approval, review
// codes) are in core/sales; this file owns the receivables table.

// Credit is what a kasbon is judged against (CORE-20 rule 4).
type Credit struct {
	Found       bool
	Archived    bool
	Limit       *int64 // nil: no limit
	Outstanding int64  // open kasbon still owed now
}

// OverLimit reports whether a new kasbon of amount takes the customer above the limit.
func (c Credit) OverLimit(amount int64) bool {
	return c.Limit != nil && c.Outstanding+amount > *c.Limit
}

// CreditOf reads the customer's limit and what they owe now. With lock the customer row is locked
// for the rest of the transaction first (FOR UPDATE), so a concurrent kasbon for the same customer
// waits and then sees this one: two sales cannot both pass the limit check on the same headroom.
func CreditOf(ctx context.Context, tx pgx.Tx, businessID, customerID uuid.UUID, lock bool) (Credit, error) {
	q := store.New(tx)
	if lock {
		_, err := q.LockCustomerForCredit(ctx, store.LockCustomerForCreditParams{BusinessID: businessID, ID: customerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return Credit{}, nil
		}
		if err != nil {
			return Credit{}, fmt.Errorf("lock customer %s: %w", customerID, err)
		}
	}
	row, err := q.CustomerCredit(ctx, store.CustomerCreditParams{BusinessID: businessID, ID: customerID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Credit{}, nil
	}
	if err != nil {
		return Credit{}, fmt.Errorf("customer credit %s: %w", customerID, err)
	}
	c := Credit{Found: true, Archived: row.ArchivedAt != nil, Outstanding: row.Outstanding}
	if row.ReceivableLimit.Valid {
		l := row.ReceivableLimit.Int64
		c.Limit = &l
	}
	return c, nil
}

// NewReceivable is the kasbon of a sale. ID is the id of the kasbon payment.
type NewReceivable struct {
	ID         uuid.UUID
	CustomerID uuid.UUID
	OrderID    uuid.UUID
	Amount     int64
	DueDate    time.Time // a date; the clock part is ignored
	CreatedBy  uuid.UUID
	ApprovedBy uuid.NullUUID
	OverLimit  bool
	CreatedAt  time.Time
	OutletID   uuid.NullUUID // for the event
	DeviceID   uuid.NullUUID
}

// OpenReceivable stores the kasbon, tells tablets (entity receivable) and announces
// receivable.created. A receivable with the same id or for the same sale already there is refused
// with RejectReceivableTaken (unprocessable).
func OpenReceivable(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, r NewReceivable) error {
	q := store.New(tx)
	n, err := q.InsertReceivable(ctx, store.InsertReceivableParams{
		ID: r.ID, BusinessID: businessID, CustomerID: r.CustomerID, OrderID: r.OrderID, Amount: r.Amount,
		DueDate: Date(r.DueDate), CreatedBy: r.CreatedBy, ApprovedBy: r.ApprovedBy, OverLimit: r.OverLimit,
		CreatedAt: r.CreatedAt,
	})
	if err != nil {
		return fmt.Errorf("insert receivable %s: %w", r.ID, err)
	}
	if n == 0 {
		return apperr.New(apperr.KindUnprocessable, RejectReceivableTaken, "Kasbon sudah ada").
			WithDetail("Kasbon %s atau kasbon untuk pesanan %s sudah tercatat.", r.ID, r.OrderID)
	}
	if err := Changed(ctx, tx, businessID, EntityReceivable, r.ID, "upsert"); err != nil {
		return err
	}
	// A customer with an open kasbon is always on the tablets, even above api.MaxDeviceCustomers:
	// announce it so a tablet that did not keep it gets it with its kasbon.
	if err := Changed(ctx, tx, businessID, EntityCustomer, r.CustomerID, "upsert"); err != nil {
		return err
	}
	ev, err := events.New("receivable.created", businessID, map[string]any{
		"receivable_id": r.ID, "customer_id": r.CustomerID, "order_id": r.OrderID, "amount": r.Amount,
		"due_date": r.DueDate.Format(time.DateOnly), "over_limit": r.OverLimit,
	})
	if err != nil {
		return err
	}
	ev.OutletID, ev.DeviceID = r.OutletID, r.DeviceID
	ev.ActorID = uuid.NullUUID{UUID: r.CreatedBy, Valid: r.CreatedBy != uuid.Nil}
	if !r.CreatedAt.IsZero() && !r.CreatedAt.After(time.Now()) {
		ev.OccurredAt = r.CreatedAt.UTC()
	}
	return events.Publish(ctx, tx, ev)
}

// Changed writes change_log for a business-scoped entity of this domain.
func Changed(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, entity string, id uuid.UUID, op string) error {
	if err := store.New(tx).InsertChangeLog(ctx, store.InsertChangeLogParams{BusinessID: businessID, Entity: entity, EntityID: id, Op: op}); err != nil {
		return fmt.Errorf("change log %s %s: %w", entity, id, err)
	}
	return nil
}

// Date is a calendar date for the database.
func Date(t time.Time) pgtype.Date {
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

// ParseDate reads YYYY-MM-DD.
func ParseDate(s string) (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, s)
	return t, err == nil
}
