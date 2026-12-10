package loyalty

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/loyalty/store"
	"pos/api/internal/platform/events"
)

// Core events this module reacts to (events.md section 3).
const (
	eventOrderPaid      = "order.paid"
	eventOrderVoided    = "order.voided"
	eventRefundCreated  = "refund.created"
	statusFullyRefunded = "refunded"
)

// handlePoints routes the three events of the module's one subscription.
func handlePoints(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	switch ev.Type {
	case eventOrderPaid:
		return handlePaid(ctx, tx, ev)
	case eventOrderVoided:
		return handleVoided(ctx, tx, ev)
	case eventRefundCreated:
		return handleRefund(ctx, tx, ev)
	}
	return fmt.Errorf("loyalty: unexpected event %s", ev.Type)
}

// handlePaid gives points for a paid order that has a customer. Idempotent twice over: the dispatcher
// commits it with the delivery row, and the ledger refuses a second "earn:<order>".
//
// The base is the order total as paid (after discounts, with tax, service and rounding), which is all
// the event carries. The tier counts the lifetime points before this order.
func handlePaid(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		OrderID    uuid.UUID  `json:"order_id"`
		Total      *int64     `json:"total"`
		CustomerID *uuid.UUID `json:"customer_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.Total == nil || p.OrderID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa order_id atau total", ev.Type, ev.ID)
	}
	if p.CustomerID == nil || *p.CustomerID == uuid.Nil {
		return nil // a sale without a customer earns nothing
	}
	q := store.New(tx)
	if _, err := q.CustomerExists(ctx, store.CustomerExistsParams{BusinessID: ev.BusinessID, ID: *p.CustomerID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // a customer the server does not know: nobody to credit
		}
		return fmt.Errorf("customer %s: %w", *p.CustomerID, err)
	}
	// An order that is already fully refunded or voided (this event came late: the module was off, or the first try
	// died) earns nothing: its refund found no points to take back, so the points would stay for good.
	if st, err := q.OrderStatus(ctx, store.OrderStatusParams{BusinessID: ev.BusinessID, ID: p.OrderID}); err == nil {
		if st == statusFullyRefunded || st == "voided" {
			return nil
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("order status: %w", err)
	}
	rules, err := loadRules(ctx, q, ev.BusinessID)
	if err != nil {
		return err
	}
	tiers, err := loadTiers(ctx, q, ev.BusinessID)
	if err != nil {
		return err
	}
	var lifetime int64
	if b, err := q.GetBalance(ctx, store.GetBalanceParams{BusinessID: ev.BusinessID, CustomerID: *p.CustomerID}); err == nil {
		if !b.Active {
			return nil // a member switched off earns nothing
		}
		lifetime = b.LifetimePoints
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("balance: %w", err)
	}
	mult := int64(BP)
	if t, ok := TierFor(tiers, lifetime); ok {
		mult = t.MultiplierBP
	}
	pointRules, err := loadPointRules(ctx, q, ev.BusinessID)
	if err != nil {
		return err
	}
	var lines []EarnLine
	if len(pointRules) > 0 { // no rule: the order's lines are not even read (the old behaviour)
		if lines, err = loadEarnLines(ctx, q, ev.BusinessID, p.OrderID); err != nil {
			return err
		}
	}
	points := EarnPointsWithRules(*p.Total, lines, pointRules, rules, mult)
	if points == 0 {
		return nil
	}
	_, _, err = post(ctx, q, ev.BusinessID, posting{
		Customer: *p.CustomerID, Kind: kindEarn, Points: points, OrderID: uuid.NullUUID{UUID: p.OrderID, Valid: true},
		Base: p.Total, Key: "earn:" + p.OrderID.String(), At: ev.OccurredAt, By: ev.ActorID,
	})
	return err
}

// orderPoints is what the ledger holds for one order.
type orderPoints struct {
	customer  uuid.UUID
	earned    int64 // the earn row
	base      int64 // the order total the earn row was computed on
	reversed  int64 // reverse_earn rows, positive
	redeemed  int64 // redeem rows, positive
	restored  int64 // restore_redeem rows
	hasEarn   bool
	hasRedeem bool
}

func (o orderPoints) remaining() int64 { return o.earned - o.reversed }

func loadOrderPoints(ctx context.Context, q *store.Queries, businessID, orderID uuid.UUID) (orderPoints, error) {
	rows, err := q.LedgerOfOrder(ctx, store.LedgerOfOrderParams{BusinessID: businessID, OrderID: uuid.NullUUID{UUID: orderID, Valid: true}})
	if err != nil {
		return orderPoints{}, fmt.Errorf("ledger of order %s: %w", orderID, err)
	}
	var o orderPoints
	for _, r := range rows {
		switch r.Kind {
		case kindEarn:
			o.customer, o.hasEarn, o.earned = r.CustomerID, true, o.earned+int64(r.Points)
			if r.BaseAmount.Valid {
				o.base = r.BaseAmount.Int64
			}
		case kindReverseEarn:
			o.reversed += -int64(r.Points)
		case kindRedeem:
			o.customer, o.hasRedeem, o.redeemed = r.CustomerID, true, o.redeemed-int64(r.Points)
		case kindRestoreRedeem:
			o.restored += int64(r.Points)
		}
	}
	return o, nil
}

// takeBack reverses points of an order: `reverse` of the earned ones, and, with restore, the redeemed
// ones that were not given back yet. keyID names the cause (refund or order) so each is done once.
func takeBack(ctx context.Context, q *store.Queries, ev events.Event, orderID uuid.UUID, o orderPoints, reverse int64, restore bool, keyID uuid.UUID) error {
	order := uuid.NullUUID{UUID: orderID, Valid: true}
	if reverse > 0 {
		if _, _, err := post(ctx, q, ev.BusinessID, posting{
			Customer: o.customer, Kind: kindReverseEarn, Points: -reverse, OrderID: order,
			Key: "reverse:" + keyID.String(), At: ev.OccurredAt, By: ev.ActorID,
		}); err != nil {
			return err
		}
	}
	if restore && o.hasRedeem && o.redeemed-o.restored > 0 {
		if _, _, err := post(ctx, q, ev.BusinessID, posting{
			Customer: o.customer, Kind: kindRestoreRedeem, Points: o.redeemed - o.restored, OrderID: order,
			Key: "restore:" + orderID.String(), At: ev.OccurredAt, By: ev.ActorID,
		}); err != nil {
			return err
		}
	}
	return nil
}

// handleVoided takes back everything of an order that is voided: the earned points and the redeemed
// ones. (A paid order cannot be voided, it is refunded; this covers a bill that took points first.)
func handleVoided(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		OrderID uuid.UUID `json:"order_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.OrderID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa order_id", ev.Type, ev.ID)
	}
	q := store.New(tx)
	o, err := loadOrderPoints(ctx, q, ev.BusinessID, p.OrderID)
	if err != nil {
		return err
	}
	if !o.hasEarn && !o.hasRedeem {
		return nil
	}
	return takeBack(ctx, q, ev, p.OrderID, o, max(o.remaining(), 0), true, p.OrderID)
}

// handleRefund takes back the share of the earned points that the refund is of the order, and, when
// the refund closes the order ("refunded"), all that is left and the redeemed points too.
func handleRefund(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p struct {
		RefundID    uuid.UUID `json:"refund_id"`
		OrderID     uuid.UUID `json:"order_id"`
		Total       int64     `json:"total"`
		OrderStatus string    `json:"order_status"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.OrderID == uuid.Nil || p.RefundID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa refund_id atau order_id", ev.Type, ev.ID)
	}
	q := store.New(tx)
	o, err := loadOrderPoints(ctx, q, ev.BusinessID, p.OrderID)
	if err != nil {
		return err
	}
	if !o.hasEarn && !o.hasRedeem {
		return nil
	}
	full := p.OrderStatus == statusFullyRefunded
	if !full {
		// A reward line given back (partial refund) returns its points; a refund that closes the order restores all
		// redeemed points below.
		if err := restoreRewardLines(ctx, q, ev, p.OrderID, p.RefundID); err != nil {
			return err
		}
	}
	reverse := ReversePoints(o.earned, o.base, p.Total, o.remaining())
	if full {
		reverse = max(o.remaining(), 0)
	}
	return takeBack(ctx, q, ev, p.OrderID, o, reverse, full, p.RefundID)
}

// restoreRewardLines gives back the points of the reward lines (bought with points, key reward:<line>) that a refund
// returns. Once per line (key restore_reward:<line>); decided in docs/specs/modules/loyalty.md.
func restoreRewardLines(ctx context.Context, q *store.Queries, ev events.Event, orderID, refundID uuid.UUID) error {
	lineIDs, err := q.RefundedLineIDs(ctx, store.RefundedLineIDsParams{BusinessID: ev.BusinessID, RefundID: refundID})
	if err != nil || len(lineIDs) == 0 {
		return err
	}
	entries, err := q.LedgerOfOrder(ctx, store.LedgerOfOrderParams{BusinessID: ev.BusinessID, OrderID: uuid.NullUUID{UUID: orderID, Valid: true}})
	if err != nil {
		return err
	}
	cost := map[string]store.LedgerOfOrderRow{}
	for _, e := range entries {
		if e.Kind == kindRedeem && e.SourceKey != "" {
			cost[e.SourceKey] = e
		}
	}
	for _, id := range lineIDs {
		e, ok := cost["reward:"+id.String()]
		if !ok || e.Points >= 0 {
			continue
		}
		if _, _, err := post(ctx, q, ev.BusinessID, posting{
			Customer: e.CustomerID, Kind: kindRestoreRedeem, Points: -int64(e.Points), OrderID: uuid.NullUUID{UUID: orderID, Valid: true},
			RefundID: uuid.NullUUID{UUID: refundID, Valid: true}, Key: "restore_reward:" + id.String(), At: ev.OccurredAt, By: ev.ActorID,
		}); err != nil {
			return err
		}
	}
	return nil
}
