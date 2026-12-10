package recipes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/recipes/api"
	"pos/api/internal/modules/recipes/store"
	"pos/api/internal/platform/events"
)

type salesPayload struct {
	OrderID  uuid.UUID `json:"order_id"`
	RefundID uuid.UUID `json:"refund_id"`
}

// handle runs in its own transaction with the delivery row (events.md section 2). Every movement it
// writes is keyed by its source line, so a redelivery writes nothing.
func handle(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p salesPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return fmt.Errorf("recipes: payload of %s %s: %w", ev.Type, ev.ID, err)
	}
	switch ev.Type {
	case evOrderPaid:
		return consume(ctx, tx, ev, p.OrderID)
	case evOrderVoided, evOrderLineVoid:
		return giveBackVoid(ctx, tx, ev, p.OrderID)
	case evRefundCreated:
		return giveBackRefund(ctx, tx, ev, p.RefundID)
	}
	return nil
}

// derivedID makes the movement id from its source, so the id is the same on every delivery.
func derivedID(reason string, lineID, ingredientID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(lineID, []byte("fnb.recipes:"+reason+":"+ingredientID.String()))
}

type sourced struct {
	ev           events.Event
	reason       string
	refType      string
	refID        uuid.UUID
	lineID       uuid.UUID
	ingredientID uuid.UUID
	outlet       uuid.NullUUID
	delta        int64
}

// writeSourced appends a movement of a sale and moves the balance, once per source line.
func writeSourced(ctx context.Context, q *store.Queries, s sourced) error {
	if s.delta == 0 {
		return nil
	}
	// Lock before the write so the balance moves under the same lock as a count of this ingredient.
	if _, err := q.LockIngredient(ctx, store.LockIngredientParams{BusinessID: s.ev.BusinessID, ID: s.ingredientID}); err != nil {
		return fmt.Errorf("recipes: ingredient %s: %w", s.ingredientID, err)
	}
	_, err := q.InsertMovement(ctx, store.InsertMovementParams{
		ID: derivedID(s.reason, s.lineID, s.ingredientID), BusinessID: s.ev.BusinessID, IngredientID: s.ingredientID,
		OutletID: s.outlet, QtyDelta: s.delta, Reason: s.reason,
		RefType:   pgtype.Text{String: s.refType, Valid: true},
		RefID:     uuid.NullUUID{UUID: s.refID, Valid: true},
		RefLineID: uuid.NullUUID{UUID: s.lineID, Valid: true},
		CreatedBy: s.ev.ActorID, CreatedAt: s.ev.OccurredAt,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // already written by an earlier delivery
	}
	if err != nil {
		return fmt.Errorf("recipes: movement of line %s: %w", s.lineID, err)
	}
	if err := q.AddOnHand(ctx, store.AddOnHandParams{BusinessID: s.ev.BusinessID, ID: s.ingredientID, Delta: s.delta}); err != nil {
		return fmt.Errorf("recipes: balance of %s: %w", s.ingredientID, err)
	}
	return nil
}

// consume takes the ingredients of every active line of a paid order. A line whose variant has no
// recipe takes nothing. The balance may go below zero: a sale is never blocked for it.
func consume(ctx context.Context, tx pgx.Tx, ev events.Event, orderID uuid.UUID) error {
	q := store.New(tx)
	outlet, err := q.OrderOutlet(ctx, store.OrderOutletParams{BusinessID: ev.BusinessID, ID: orderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the event names no order of this business
	}
	if err != nil {
		return fmt.Errorf("recipes: order %s: %w", orderID, err)
	}
	rows, err := q.SaleLinesWithRecipe(ctx, store.SaleLinesWithRecipeParams{BusinessID: ev.BusinessID, OrderID: orderID})
	if err != nil {
		return fmt.Errorf("recipes: lines of order %s: %w", orderID, err)
	}
	// Always lock ingredients in id order, so two orders that share ingredients cannot wait on each other.
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].IngredientID.String() < rows[j].IngredientID.String() })
	for _, r := range rows {
		milli, err := parseMilli(r.LineQty)
		if err != nil {
			return fmt.Errorf("recipes: line %s: %w", r.LineID, err)
		}
		if err := writeSourced(ctx, q, sourced{
			ev: ev, reason: api.ReasonConsume, refType: "order", refID: orderID, lineID: r.LineID,
			ingredientID: r.IngredientID, outlet: uuid.NullUUID{UUID: outlet, Valid: true},
			delta: -consumption(r.RecipeQty, milli),
		}); err != nil {
			return err
		}
	}
	return nil
}

// giveBackVoid returns what voided lines had consumed, once per line (reasoning of core/stock).
func giveBackVoid(ctx context.Context, tx pgx.Tx, ev events.Event, orderID uuid.UUID) error {
	q := store.New(tx)
	rows, err := q.VoidedLinesConsumed(ctx, store.VoidedLinesConsumedParams{BusinessID: ev.BusinessID, OrderID: orderID})
	if err != nil {
		return fmt.Errorf("recipes: voided lines of order %s: %w", orderID, err)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].IngredientID.String() < rows[j].IngredientID.String() })
	for _, r := range rows {
		if err := writeSourced(ctx, q, sourced{
			ev: ev, reason: api.ReasonVoidReturn, refType: "order", refID: orderID, lineID: r.LineID.UUID,
			ingredientID: r.IngredientID, outlet: r.OutletID, delta: r.Qty,
		}); err != nil {
			return err
		}
	}
	return nil
}

// giveBackRefund returns the share of the ingredients that a refund takes back, when the refund
// says "kembalikan ke stok" (restock). Food already made is not put back otherwise.
func giveBackRefund(ctx context.Context, tx pgx.Tx, ev events.Event, refundID uuid.UUID) error {
	q := store.New(tx)
	r, err := q.RefundRestock(ctx, store.RefundRestockParams{BusinessID: ev.BusinessID, ID: refundID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("recipes: refund %s: %w", refundID, err)
	}
	if !r.Restock {
		return nil
	}
	rows, err := q.RefundLinesConsumed(ctx, store.RefundLinesConsumedParams{BusinessID: ev.BusinessID, RefundID: refundID})
	if err != nil {
		return fmt.Errorf("recipes: lines of refund %s: %w", refundID, err)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].IngredientID.String() < rows[j].IngredientID.String() })
	for _, l := range rows {
		refundMilli, err := parseMilli(l.RefundQty)
		if err != nil {
			return fmt.Errorf("recipes: refund line %s: %w", l.RefundLineID, err)
		}
		lineMilli, err := parseMilli(l.LineQty)
		if err != nil {
			return fmt.Errorf("recipes: refund line %s: %w", l.RefundLineID, err)
		}
		if err := writeSourced(ctx, q, sourced{
			ev: ev, reason: api.ReasonRefundReturn, refType: "refund", refID: refundID, lineID: l.RefundLineID,
			ingredientID: l.IngredientID, outlet: l.OutletID,
			delta: giveBack(l.Consumed, l.Returned, refundMilli, lineMilli),
		}); err != nil {
			return err
		}
	}
	return nil
}
