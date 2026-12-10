package stock

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/stock/api"
	"pos/api/internal/core/stock/store"
)

const refTypeMarketplace = "marketplace_order"

// Marketplace is the stock side of marketplace orders (api.ExternalSaleRecorder). It holds no state.
type Marketplace struct{}

var _ api.ExternalSaleRecorder = Marketplace{}

// RecordExternalSale implements api.ExternalSaleRecorder: one movement per tracked line, keyed by the module's
// order line id (unique source line per reason), so a resent order or cancellation writes nothing twice. It goes
// through recordSalesMovement, so a count that already saw the shelf is kept consistent like for a till sale.
func (Marketplace) RecordExternalSale(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in api.ExternalSale) ([]uuid.UUID, error) {
	q := store.New(tx)
	ok, err := q.OutletIsActive(ctx, store.OutletIsActiveParams{BusinessID: businessID, ID: in.OutletID})
	if err != nil {
		return nil, fmt.Errorf("marketplace stock outlet: %w", err)
	}
	if !ok {
		return nil, api.ErrNotFound.WithDetail("Outlet %s tidak ada.", in.OutletID)
	}
	reason, note, sign := api.ReasonMarketplaceSale, "Marketplace "+in.Number, int64(-1)
	if in.Return {
		reason, note, sign = api.ReasonMarketplaceReturn, "Batal marketplace "+in.Number, 1
	}
	var applied []uuid.UUID
	for _, l := range in.Lines {
		qty, err := parseQty(l.Qty)
		if err != nil || qty <= 0 {
			return nil, invalid("jumlah %q tidak valid.", l.Qty)
		}
		v, err := q.VariantForStock(ctx, store.VariantForStockParams{BusinessID: businessID, ID: l.VariantID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (v.Archived || !v.TrackStock)) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("marketplace stock variant %s: %w", l.VariantID, err)
		}
		if err := recordSalesMovement(ctx, tx, movement{
			ID: derivedID(reason, l.LineID.String()), BusinessID: businessID, OutletID: in.OutletID, VariantID: l.VariantID,
			Qty: sign * qty, Reason: reason, RefType: refTypeMarketplace, RefID: in.OrderID, RefLineID: l.LineID,
			Note: note, CreatedAt: in.At,
		}); err != nil {
			return nil, err
		}
		applied = append(applied, l.LineID)
	}
	return applied, nil
}
