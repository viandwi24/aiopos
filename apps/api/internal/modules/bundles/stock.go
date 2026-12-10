package bundles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/bundles/store"
	"pos/api/internal/platform/events"
)

type salesPayload struct {
	OrderID  uuid.UUID `json:"order_id"`
	RefundID uuid.UUID `json:"refund_id"`
}

func handler(rec stockapi.BundleStockRecorder) events.Handler {
	return func(ctx context.Context, tx pgx.Tx, ev events.Event) error {
		var p salesPayload
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("bundles: payload of %s %s: %w", ev.Type, ev.ID, err)
		}
		switch ev.Type {
		case evOrderPaid:
			return takeSale(ctx, tx, rec, ev, p.OrderID)
		case evRefundCreated:
			return giveBackRefund(ctx, tx, rec, ev, p.RefundID)
		}
		return nil
	}
}

// snapshotID is the id of the copy row of a component of a sold line, so it is the same on every delivery. It is also
// the key of the component's stock movement.
func snapshotID(orderLineID, componentVariantID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(orderLineID, []byte("retail.bundles:sale:"+componentVariantID.String()))
}

// returnID is the key of the stock movement that gives a component back for a refund line.
func returnID(refundLineID, componentVariantID uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(refundLineID, []byte("retail.bundles:return:"+componentVariantID.String()))
}

// ComponentMilli is the stock a component takes (or gives back): its quantity per bundle times the bundles sold (or
// refunded) in thousandths. Whole numbers all the way, so a refund of part of a line returns exactly its share.
func ComponentMilli(qtyPer int32, bundlesMilli int64) int64 { return int64(qtyPer) * bundlesMilli }

// takeSale copies the components of every bundle line of a paid order (once per line) and takes them from the stock of
// the order's outlet. Idempotent: the copy rows and the movements are keyed by their source. Stock may go below zero.
func takeSale(ctx context.Context, tx pgx.Tx, rec stockapi.BundleStockRecorder, ev events.Event, orderID uuid.UUID) error {
	q := store.New(tx)
	o, err := q.OrderForBundles(ctx, store.OrderForBundlesParams{BusinessID: ev.BusinessID, ID: orderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the event names no order of this business
	}
	if err != nil {
		return fmt.Errorf("bundles: order %s: %w", orderID, err)
	}
	lines, err := q.SaleLinesOfBundles(ctx, store.SaleLinesOfBundlesParams{BusinessID: ev.BusinessID, OrderID: orderID})
	if err != nil {
		return fmt.Errorf("bundles: lines of order %s: %w", orderID, err)
	}
	if len(lines) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(lines))
	for _, l := range lines {
		ids = append(ids, l.ID)
	}
	have, err := q.SnapshotOfLine(ctx, store.SnapshotOfLineParams{BusinessID: ev.BusinessID, LineIds: ids})
	if err != nil {
		return fmt.Errorf("bundles: snapshot of order %s: %w", orderID, err)
	}
	copied := map[uuid.UUID]bool{}
	for _, h := range have {
		copied[h.OrderLineID] = true
	}
	for _, l := range lines {
		if copied[l.ID] {
			continue // a line that already has its copy (made by an earlier delivery) keeps it
		}
		if err := copyComponents(ctx, q, ev.BusinessID, orderID, l.ID, l.ProductID, o.CreatedAt, ev.OccurredAt); err != nil {
			return err
		}
	}
	rows, err := q.SnapshotOfLine(ctx, store.SnapshotOfLineParams{BusinessID: ev.BusinessID, LineIds: ids})
	if err != nil {
		return fmt.Errorf("bundles: snapshot of order %s: %w", orderID, err)
	}
	qty := map[uuid.UUID]int64{}
	for _, l := range lines {
		qty[l.ID] = l.QtyMilli
	}
	in := stockapi.BundleStock{RefID: orderID, OutletID: o.OutletID, ActorID: ev.ActorID, DeviceID: ev.DeviceID, At: ev.OccurredAt}
	for _, r := range rows {
		in.Lines = append(in.Lines, stockapi.BundleStockLine{
			LineID: r.ID, VariantID: r.ComponentVariantID, QtyMilli: ComponentMilli(r.QtyPer, qty[r.OrderLineID]),
		})
	}
	return record(ctx, tx, rec, ev.BusinessID, in)
}

// copyComponents writes the copy rows of one bundle line from the contents the bundle had when the order was made
// (the version valid at orderAt, the order's created_at; offline sales carry their own time), not the contents it has
// when the event is processed. Idempotent: the rows are keyed by line and component and a second insert does nothing.
// A bundle that was removed by then has nothing to take.
func copyComponents(ctx context.Context, q *store.Queries, businessID, orderID, lineID, productID uuid.UUID, orderAt, at time.Time) error {
	var ver struct {
		ID      uuid.UUID
		Removed bool
	}
	found, err := q.VersionAt(ctx, store.VersionAtParams{BusinessID: businessID, ProductID: productID, At: orderAt})
	if err == nil {
		ver.ID, ver.Removed = found.ID, found.Removed
	} else if errors.Is(err, pgx.ErrNoRows) {
		var first store.FirstVersionRow
		if first, err = q.FirstVersion(ctx, store.FirstVersionParams{BusinessID: businessID, ProductID: productID}); err == nil {
			ver.ID, ver.Removed = first.ID, first.Removed
		}
	}
	type item struct {
		Variant uuid.UUID
		Qty     int32
		Cost    pgtype.Int8
	}
	var items []item
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// No version: contents written straight into bundles_items (demo data), never saved through the service.
		cur, cerr := q.CurrentItemsWithCost(ctx, store.CurrentItemsWithCostParams{BusinessID: businessID, ProductID: productID})
		if cerr != nil {
			return fmt.Errorf("bundles: components of product %s: %w", productID, cerr)
		}
		for _, it := range cur {
			items = append(items, item{it.ComponentVariantID, it.Qty, it.Cost})
		}
	case err != nil:
		return fmt.Errorf("bundles: version of product %s: %w", productID, err)
	case ver.Removed:
		return nil
	default:
		vi, verr := q.ItemsOfVersionWithCost(ctx, store.ItemsOfVersionWithCostParams{BusinessID: businessID, VersionID: ver.ID})
		if verr != nil {
			return fmt.Errorf("bundles: components of product %s: %w", productID, verr)
		}
		for _, it := range vi {
			items = append(items, item{it.ComponentVariantID, it.Qty, it.Cost})
		}
	}
	for _, it := range items {
		if _, err := q.InsertOrderLine(ctx, store.InsertOrderLineParams{
			ID: snapshotID(lineID, it.Variant), BusinessID: businessID, OrderID: orderID, OrderLineID: lineID,
			ComponentVariantID: it.Variant, QtyPer: it.Qty, UnitCost: it.Cost, CreatedAt: at,
		}); err != nil {
			return fmt.Errorf("bundles: copy of line %s: %w", lineID, err)
		}
	}
	return nil
}

// record writes the movements in a fixed variant order, so two orders that share components cannot wait on each other.
func record(ctx context.Context, tx pgx.Tx, rec stockapi.BundleStockRecorder, businessID uuid.UUID, in stockapi.BundleStock) error {
	if len(in.Lines) == 0 {
		return nil
	}
	sort.SliceStable(in.Lines, func(i, j int) bool { return in.Lines[i].VariantID.String() < in.Lines[j].VariantID.String() })
	return rec.RecordBundleStock(ctx, tx, businessID, in)
}

// giveBackRefund returns the components of refunded bundle lines when the cashier left "kembalikan ke stok" on (the
// same rule as the core): the refunded quantity of bundles times each component's quantity, to the outlet of the sale
// (the order's outlet, where the components were taken from), not the outlet of the device that made the refund.
func giveBackRefund(ctx context.Context, tx pgx.Tx, rec stockapi.BundleStockRecorder, ev events.Event, refundID uuid.UUID) error {
	q := store.New(tx)
	r, err := q.RefundForBundles(ctx, store.RefundForBundlesParams{BusinessID: ev.BusinessID, ID: refundID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("bundles: refund %s: %w", refundID, err)
	}
	if !r.Restock {
		return nil // damaged goods: the refund keeps them off the shelf
	}
	lines, err := q.RefundLinesOfBundles(ctx, store.RefundLinesOfBundlesParams{BusinessID: ev.BusinessID, RefundID: r.ID})
	if err != nil {
		return fmt.Errorf("bundles: lines of refund %s: %w", r.ID, err)
	}
	in := stockapi.BundleStock{RefID: r.ID, OutletID: r.OutletID, Return: true, ActorID: ev.ActorID, DeviceID: ev.DeviceID, At: ev.OccurredAt}
	for _, l := range lines {
		in.Lines = append(in.Lines, stockapi.BundleStockLine{
			LineID: returnID(l.ID, l.ComponentVariantID), VariantID: l.ComponentVariantID, QtyMilli: ComponentMilli(l.QtyPer, l.QtyMilli),
		})
	}
	return record(ctx, tx, rec, ev.BusinessID, in)
}
