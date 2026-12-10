package stock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
	"pos/api/internal/platform/events"
)

// SubscriptionName is stored with each delivery: never rename it.
const SubscriptionName = "stock/ledger"

// Events from core/sales that move stock (docs/architecture/events.md).
const (
	evOrderPaid     = "order.paid"
	evOrderVoided   = "order.voided"
	evOrderLineVoid = "order.line_voided"
	evRefundCreated = "refund.created"
	refTypeOrder    = "order"
	refTypeRefund   = "refund"
	refTypeAdjust   = "adjustment"
	refTypeCount    = "stock_count"
)

// Subscription is the core reaction of stock to sales (CORE-28 rule 2). It is one subscription so
// the dispatcher keeps the order of a sale, its voids and its refunds for it. It runs in its own
// transaction per event; every movement it writes is keyed by its source line, so a redelivery
// writes nothing.
func Subscription() events.Subscription {
	return events.Subscription{
		Name:   SubscriptionName,
		Types:  []string{evOrderPaid, evOrderVoided, evOrderLineVoid, evRefundCreated},
		Handle: handle,
	}
}

type salesPayload struct {
	OrderID  uuid.UUID `json:"order_id"`
	RefundID uuid.UUID `json:"refund_id"`
}

func handle(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p salesPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return fmt.Errorf("stock: payload of %s %s: %w", ev.Type, ev.ID, err)
	}
	switch ev.Type {
	case evOrderPaid:
		return takeSale(ctx, tx, ev, p.OrderID)
	case evOrderVoided, evOrderLineVoid:
		return giveBackVoid(ctx, tx, ev, p.OrderID)
	case evRefundCreated:
		return giveBackRefund(ctx, tx, ev, p.RefundID)
	}
	return nil
}

// takeSale takes the active, tracked lines of a paid order from the stock of its outlet. Stock may
// go below zero: a sale is never blocked or undone for stock (rule 3, invariant 2).
func takeSale(ctx context.Context, tx pgx.Tx, ev events.Event, orderID uuid.UUID) error {
	q := store.New(tx)
	o, err := q.OrderForStock(ctx, store.OrderForStockParams{BusinessID: ev.BusinessID, ID: orderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // nothing to take: the event names no order of this business
	}
	if err != nil {
		return fmt.Errorf("stock: order %s: %w", orderID, err)
	}
	lines, err := q.SaleLines(ctx, store.SaleLinesParams{BusinessID: ev.BusinessID, OrderID: o.ID})
	if err != nil {
		return fmt.Errorf("stock: lines of order %s: %w", o.ID, err)
	}
	for _, l := range lines {
		qty, err := parseQty(l.Qty)
		if err != nil {
			return fmt.Errorf("stock: line %s: %w", l.ID, err)
		}
		if err := recordSalesMovement(ctx, tx, movement{
			ID: derivedID(api.ReasonSale, l.ID.String()), BusinessID: ev.BusinessID, OutletID: o.OutletID, VariantID: l.VariantID,
			Qty: -qty, Reason: api.ReasonSale, RefType: refTypeOrder, RefID: o.ID, RefLineID: l.ID,
			CreatedBy: ev.ActorID, DeviceID: ev.DeviceID, CreatedAt: ev.OccurredAt,
		}); err != nil {
			return err
		}
	}
	return nil
}

// giveBackVoid returns what voided lines had taken (CORE-23 rule 6). A void applies to unpaid
// orders, which took nothing, so this usually finds no line; it exists so the rule holds whatever
// order the events come in.
func giveBackVoid(ctx context.Context, tx pgx.Tx, ev events.Event, orderID uuid.UUID) error {
	lines, err := store.New(tx).VoidedLinesWithSale(ctx, store.VoidedLinesWithSaleParams{BusinessID: ev.BusinessID, OrderID: orderID})
	if err != nil {
		return fmt.Errorf("stock: voided lines of order %s: %w", orderID, err)
	}
	for _, l := range lines {
		qty, err := parseQty(l.Qty)
		if err != nil {
			return fmt.Errorf("stock: line %s: %w", l.ID, err)
		}
		if err := recordSalesMovement(ctx, tx, movement{
			ID: derivedID(api.ReasonVoid, l.ID.String()), BusinessID: ev.BusinessID, OutletID: l.OutletID, VariantID: l.VariantID,
			Qty: qty, Reason: api.ReasonVoid, RefType: refTypeOrder, RefID: orderID, RefLineID: l.ID,
			CreatedBy: ev.ActorID, DeviceID: ev.DeviceID, CreatedAt: ev.OccurredAt,
		}); err != nil {
			return err
		}
	}
	return nil
}

// giveBackRefund puts refunded goods back on the shelf when the cashier left "kembalikan ke stok"
// on (CORE-24 rule 5). Only lines whose sale took stock give anything back, to the outlet the sale
// took it from.
func giveBackRefund(ctx context.Context, tx pgx.Tx, ev events.Event, refundID uuid.UUID) error {
	q := store.New(tx)
	r, err := q.RefundForStock(ctx, store.RefundForStockParams{BusinessID: ev.BusinessID, ID: refundID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stock: refund %s: %w", refundID, err)
	}
	if !r.Restock {
		return nil // damaged goods: the refund keeps them off the shelf
	}
	lines, err := q.RefundLinesWithSale(ctx, store.RefundLinesWithSaleParams{BusinessID: ev.BusinessID, RefundID: r.ID})
	if err != nil {
		return fmt.Errorf("stock: lines of refund %s: %w", r.ID, err)
	}
	for _, l := range lines {
		qty, err := parseQty(l.Qty)
		if err != nil {
			return fmt.Errorf("stock: refund line %s: %w", l.ID, err)
		}
		if err := recordSalesMovement(ctx, tx, movement{
			ID: derivedID(api.ReasonRefund, l.ID.String()), BusinessID: ev.BusinessID, OutletID: l.OutletID, VariantID: l.VariantID,
			Qty: qty, Reason: api.ReasonRefund, RefType: refTypeRefund, RefID: r.ID, RefLineID: l.ID,
			CreatedBy: ev.ActorID, DeviceID: ev.DeviceID, CreatedAt: ev.OccurredAt,
		}); err != nil {
			return err
		}
	}
	return nil
}

// recordSalesMovement writes a movement of a sale, void or refund, and cancels it for a stock count
// that already accounted for it (CORE-29 rule 3, docs/specs/stock.md "Opname dan sinkron
// terlambat"). A count compares the shelf with the movements dated up to its start that the server
// had when it was finished. A movement dated before that start but written after the count was
// finished is on the shelf the count saw and not in its system quantity, so the opname movement
// already took it into account: a second movement, opname_late_sync, gives its effect back. The
// ledger stays append-only; the late movement and its cancellation both show in the history.
//
// One cancellation per late movement whatever the number of counts after it: the earliest completed
// count of that variant absorbed it, and later counts started from a balance that included that
// count's opname movement. The cancellation is keyed by the late movement (ref_line_id), so a
// redelivery writes nothing.
func recordSalesMovement(ctx context.Context, tx pgx.Tx, mv movement) error {
	q := store.New(tx)
	at := mv.CreatedAt.UTC()
	// Lock the counts this movement may belong to before anything else (same order as FinishCount:
	// count, then balance), so a count being finished right now either sees this movement or is
	// seen as completed below.
	if _, err := q.LockCountsFrom(ctx, store.LockCountsFromParams{BusinessID: mv.BusinessID, OutletID: mv.OutletID, At: at}); err != nil {
		return fmt.Errorf("stock: counts of outlet %s: %w", mv.OutletID, err)
	}
	wrote, err := record(ctx, tx, mv)
	if err != nil || !wrote {
		return err
	}
	c, err := q.FinishedCountCovering(ctx, store.FinishedCountCoveringParams{
		BusinessID: mv.BusinessID, OutletID: mv.OutletID, At: at, VariantID: mv.VariantID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stock: count covering movement %s: %w", mv.ID, err)
	}
	_, err = record(ctx, tx, movement{
		ID: derivedID(api.ReasonOpnameLateSync, mv.ID.String()), BusinessID: mv.BusinessID, OutletID: mv.OutletID,
		VariantID: mv.VariantID, Qty: -mv.Qty, Reason: api.ReasonOpnameLateSync, RefType: refTypeCount, RefID: c.ID,
		RefLineID: mv.ID, Note: lateSyncNote(mv.Reason), CreatedBy: mv.CreatedBy, DeviceID: mv.DeviceID, CreatedAt: c.StartedAt,
	})
	return err
}

func lateSyncNote(reason string) string {
	what := map[string]string{
		api.ReasonSale: "Penjualan", api.ReasonVoid: "Batal", api.ReasonRefund: "Refund",
		api.ReasonMarketplaceSale: "Penjualan marketplace", api.ReasonMarketplaceReturn: "Batal marketplace",
		api.ReasonUnitSale: "Konversi satuan", api.ReasonUnitReturn: "Konversi satuan (refund)",
		api.ReasonBundleSale: "Isi paket", api.ReasonBundleReturn: "Isi paket (refund)",
	}[reason]
	return what + " sebelum opname dimulai, tersinkron setelah opname selesai; sudah terhitung di opname"
}
