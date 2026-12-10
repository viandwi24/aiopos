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

// Bundles is the stock side of the module retail.bundles (api.BundleStockRecorder). It holds no state.
type Bundles struct{}

var _ api.BundleStockRecorder = Bundles{}

// RecordBundleStock implements api.BundleStockRecorder: one movement per tracked component, keyed by the module's
// line key (unique per reason), through recordSalesMovement so a count that already saw the shelf stays consistent
// like for a till sale.
func (Bundles) RecordBundleStock(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in api.BundleStock) error {
	q := store.New(tx)
	reason, refType, sign, note := api.ReasonBundleSale, refTypeOrder, int64(-1), "Isi paket"
	if in.Return {
		reason, refType, sign, note = api.ReasonBundleReturn, refTypeRefund, 1, "Isi paket (refund)"
	}
	for _, l := range in.Lines {
		if l.QtyMilli <= 0 {
			continue
		}
		v, err := q.VariantForStock(ctx, store.VariantForStockParams{BusinessID: businessID, ID: l.VariantID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (v.Archived || !v.TrackStock)) {
			continue
		}
		if err != nil {
			return fmt.Errorf("bundle stock variant %s: %w", l.VariantID, err)
		}
		if err := recordSalesMovement(ctx, tx, movement{
			ID: derivedID(reason, l.LineID.String()), BusinessID: businessID, OutletID: in.OutletID, VariantID: l.VariantID,
			Qty: sign * l.QtyMilli, Reason: reason, RefType: refType, RefID: in.RefID, RefLineID: l.LineID,
			Note: note, CreatedBy: in.ActorID, DeviceID: in.DeviceID, CreatedAt: in.At,
		}); err != nil {
			return err
		}
	}
	return nil
}
