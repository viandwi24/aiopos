package stock

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
)

const refTypePurchase = "purchase_receipt"

// Purchases is the stock side of goods receipts (api.PurchaseReceiver). It holds no state.
type Purchases struct{}

var _ api.PurchaseReceiver = Purchases{}

// ReceivePurchase implements api.PurchaseReceiver: one "purchase" movement per line, keyed by the
// receipt line id (unique source line), so a resent receipt writes nothing twice.
func (Purchases) ReceivePurchase(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in api.PurchaseReceipt) error {
	q := store.New(tx)
	ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: businessID, ID: in.OutletID})
	if err != nil {
		return fmt.Errorf("purchase receipt outlet: %w", err)
	}
	if !ok {
		return api.ErrNotFound.WithDetail("Outlet %s tidak ada.", in.OutletID)
	}
	// A shelf is being counted: goods that arrive now would be erased when the count finishes, because
	// the count takes the shelf as the truth (same rule as adjustments, counts.go). Finish or cancel it first.
	if draft, err := q.DraftCountOfOutlet(ctx, store.DraftCountOfOutletParams{BusinessID: businessID, OutletID: in.OutletID}); err == nil {
		return api.ErrCountInProgress.WithDetail("Selesaikan atau batalkan opname %s dulu, baru terima barang.", draft)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("purchase receipt count check: %w", err)
	}
	for _, l := range in.Lines {
		qty, err := parseQty(l.Qty)
		if err != nil || qty <= 0 {
			return invalid("jumlah terima %q tidak valid.", l.Qty)
		}
		// An archived variant may still receive goods that were ordered before it was archived.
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
		if _, err := record(ctx, tx, movement{
			ID: derivedID("purchase", l.LineID.String()), BusinessID: businessID, OutletID: in.OutletID, VariantID: l.VariantID,
			Qty: qty, Reason: api.ReasonPurchase, RefType: refTypePurchase, RefID: in.ReceiptID, RefLineID: l.LineID,
			Note: "Pembelian " + in.Number, CreatedBy: in.CreatedBy, CreatedAt: in.At,
		}); err != nil {
			return err
		}
		if in.UpdateCost && l.UnitCost > 0 {
			if err := q.SetVariantCost(ctx, store.SetVariantCostParams{
				BusinessID: businessID, ID: l.VariantID, Cost: pgtype.Int8{Int64: l.UnitCost, Valid: true},
			}); err != nil {
				return fmt.Errorf("variant cost %s: %w", l.VariantID, err)
			}
		}
	}
	return nil
}
