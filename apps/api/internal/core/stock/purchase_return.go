package stock

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
)

const refTypePurchaseReturn = "purchase_return"

var (
	_ api.PurchaseReturner   = Purchases{}
	_ api.PurchaseCostReader = Purchases{}
	_ api.PurchaseStock      = Purchases{}
)

// ReturnPurchase implements api.PurchaseReturner: one "purchase_return" movement per line (negative), keyed by the
// return line id, so a resent return writes nothing twice. Stock never goes below zero because of a return.
func (Purchases) ReturnPurchase(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in api.PurchaseReturn) error {
	q := store.New(tx)
	ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: businessID, ID: in.OutletID})
	if err != nil {
		return fmt.Errorf("purchase return outlet: %w", err)
	}
	if !ok {
		return api.ErrNotFound.WithDetail("Outlet %s tidak ada.", in.OutletID)
	}
	if draft, err := q.DraftCountOfOutlet(ctx, store.DraftCountOfOutletParams{BusinessID: businessID, OutletID: in.OutletID}); err == nil {
		return api.ErrCountInProgress.WithDetail("Selesaikan atau batalkan opname %s dulu, baru kirim retur.", draft)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("purchase return count check: %w", err)
	}
	lines := append([]api.PurchaseReturnLine(nil), in.Lines...)
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].VariantID.String() < lines[j].VariantID.String() })
	// A variant on two lines must have enough for both: add up per variant before checking.
	want := map[uuid.UUID]int64{}
	for _, l := range lines {
		qty, err := parseQty(l.Qty)
		if err != nil || qty <= 0 {
			return invalid("jumlah retur %q tidak valid.", l.Qty)
		}
		want[l.VariantID] += qty
	}
	checked := map[uuid.UUID]bool{}
	for _, l := range lines {
		v, err := q.VariantForStock(ctx, store.VariantForStockParams{BusinessID: businessID, ID: l.VariantID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Varian %s tidak ada.", l.VariantID)
		}
		if err != nil {
			return err
		}
		if !v.TrackStock {
			return api.ErrNotTracked.WithDetail("Nyalakan lacak stok produk %s dulu.", v.ProductName)
		}
		if !checked[l.VariantID] {
			checked[l.VariantID] = true
			have, err := q.LockOnHandMilli(ctx, store.LockOnHandMilliParams{BusinessID: businessID, OutletID: in.OutletID, VariantID: l.VariantID})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("purchase return on hand %s: %w", l.VariantID, err)
			}
			if have < want[l.VariantID] {
				return api.ErrInsufficientStock.WithDetail("Stok %s di outlet ini tidak cukup untuk diretur.", v.ProductName)
			}
		}
		qty, _ := parseQty(l.Qty)
		if _, err := record(ctx, tx, movement{
			ID: derivedID("purchase_return", l.LineID.String()), BusinessID: businessID, OutletID: in.OutletID, VariantID: l.VariantID,
			Qty: -qty, Reason: api.ReasonPurchaseReturn, RefType: refTypePurchaseReturn, RefID: in.ReturnID, RefLineID: l.LineID,
			Note: "Retur pembelian " + in.Number, CreatedBy: in.CreatedBy, CreatedAt: in.At,
		}); err != nil {
			return err
		}
	}
	return nil
}

// CostBasis implements api.PurchaseCostReader.
func (Purchases) CostBasis(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]api.CostBasis, error) {
	rows, err := store.New(tx).PurchaseCostBasis(ctx, store.PurchaseCostBasisParams{BusinessID: businessID, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("purchase cost basis: %w", err)
	}
	out := make(map[uuid.UUID]api.CostBasis, len(rows))
	for _, r := range rows {
		b := api.CostBasis{OnHandMilli: r.OnHandMilli}
		if r.Cost.Valid {
			c := r.Cost.Int64
			b.Cost = &c
		}
		out[r.VariantID] = b
	}
	return out, nil
}
