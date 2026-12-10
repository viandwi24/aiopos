// Package stock keeps stock as a ledger (docs/specs/stock.md, CORE-28 and CORE-29, ADR-0008):
// every change is a new stock_movements row, and stock_balances is the running sum, written in the
// same transaction as the movement. Nothing here updates or deletes a movement.
//
// Movements come from four places: sales, voids and refunds (events from core/sales, see
// events.go), manual adjustments (admin and the stock.adjust mutation), and stock counts (opname).
// Each source line moves stock at most once: the movement id is derived from the source and a
// unique index on the source line refuses a second one, so a redelivered event changes nothing.
package stock

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
	"pos/api/internal/platform/events"
)

// idSpace derives the id of a movement the server writes for a source (sale line, refund line,
// count and variant). Same source, same id: retries cannot write a second row.
var idSpace = uuid.MustParse("6f0c3b8e-3c55-4d6f-9b1e-6d1b5c0a7d21")

func derivedID(parts ...string) uuid.UUID {
	key := ""
	for _, p := range parts {
		key += p + "/"
	}
	return uuid.NewSHA1(idSpace, []byte(key))
}

// movement is one row to write.
type movement struct {
	ID           uuid.UUID
	BusinessID   uuid.UUID
	OutletID     uuid.UUID
	VariantID    uuid.UUID
	Qty          int64 // thousandths, signed, not zero
	Reason       string
	AdjustReason string
	RefType      string
	RefID        uuid.UUID
	RefLineID    uuid.UUID
	Note         string
	CreatedBy    uuid.NullUUID
	DeviceID     uuid.NullUUID
	CreatedAt    time.Time
}

func nullID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

// record writes a movement, adds it to the balance and announces it. It reports false, having
// written nothing, when the movement exists already (same id or same source line).
func record(ctx context.Context, tx pgx.Tx, mv movement) (bool, error) {
	if mv.Qty == 0 {
		return false, nil
	}
	q := store.New(tx)
	qty := formatQty(mv.Qty)
	_, err := q.InsertMovement(ctx, store.InsertMovementParams{
		ID: mv.ID, BusinessID: mv.BusinessID, OutletID: mv.OutletID, VariantID: mv.VariantID, Qty: qty,
		Reason: mv.Reason, AdjustReason: text(mv.AdjustReason), RefType: text(mv.RefType), RefID: nullID(mv.RefID),
		RefLineID: nullID(mv.RefLineID), Note: text(mv.Note), CreatedBy: mv.CreatedBy, DeviceID: mv.DeviceID,
		CreatedAt: mv.CreatedAt.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("insert stock movement %s: %w", mv.ID, err)
	}
	bal, err := q.ApplyBalance(ctx, store.ApplyBalanceParams{BusinessID: mv.BusinessID, OutletID: mv.OutletID, VariantID: mv.VariantID, Qty: qty})
	if err != nil {
		return false, fmt.Errorf("stock balance of %s: %w", mv.VariantID, err)
	}

	if err := announce(ctx, tx, mv, api.EventMovementRecorded, map[string]any{
		"movement_id": mv.ID, "variant_id": mv.VariantID, "qty_delta": qty, "reason": mv.Reason,
		"on_hand": tidyQty(bal.OnHand),
	}); err != nil {
		return false, err
	}
	// Low stock (CORE-28 rule 4) and negative stock (rule 3) are announced when this movement
	// crosses the line, not on every movement below it.
	if bal.CrossedMin || bal.WentNegative {
		payload := map[string]any{
			"variant_id": mv.VariantID, "on_hand": tidyQty(bal.OnHand), "negative": bal.WentNegative,
			"min_stock": nil,
		}
		if bal.MinStock != "" {
			payload["min_stock"] = tidyQty(bal.MinStock)
		}
		if err := announce(ctx, tx, mv, api.EventLow, payload); err != nil {
			return false, err
		}
	}
	return true, nil
}

func announce(ctx context.Context, tx pgx.Tx, mv movement, typ string, payload map[string]any) error {
	ev, err := events.New(typ, mv.BusinessID, payload)
	if err != nil {
		return err
	}
	ev.OutletID, ev.DeviceID, ev.ActorID = nullID(mv.OutletID), mv.DeviceID, mv.CreatedBy
	if !mv.CreatedAt.IsZero() && !mv.CreatedAt.After(time.Now()) {
		ev.OccurredAt = mv.CreatedAt.UTC()
	}
	return events.Publish(ctx, tx, ev)
}
