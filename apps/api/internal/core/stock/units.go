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

// Units is the stock side of the module retail.units (api.UnitStockRecorder). It holds no state.
type Units struct{}

var _ api.UnitStockRecorder = Units{}

// RecordUnitStock implements api.UnitStockRecorder: one movement per tracked line with a non-zero extra quantity,
// keyed by the source line (unique per reason), through recordSalesMovement so a count that already saw the shelf
// stays consistent like for a till sale.
func (Units) RecordUnitStock(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in api.UnitStock) error {
	q := store.New(tx)
	reason, refType, sign, note := api.ReasonUnitSale, refTypeOrder, int64(-1), "Konversi satuan"
	if in.Return {
		reason, refType, sign, note = api.ReasonUnitReturn, refTypeRefund, 1, "Konversi satuan (refund)"
	}
	for _, l := range in.Lines {
		if l.ExtraMilli == 0 {
			continue
		}
		v, err := q.VariantForStock(ctx, store.VariantForStockParams{BusinessID: businessID, ID: l.VariantID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (v.Archived || !v.TrackStock)) {
			continue
		}
		if err != nil {
			return fmt.Errorf("unit stock variant %s: %w", l.VariantID, err)
		}
		if err := recordSalesMovement(ctx, tx, movement{
			ID: derivedID(reason, l.LineID.String()), BusinessID: businessID, OutletID: in.OutletID, VariantID: l.VariantID,
			Qty: sign * l.ExtraMilli, Reason: reason, RefType: refType, RefID: in.RefID, RefLineID: l.LineID,
			Note: note, CreatedBy: in.ActorID, DeviceID: in.DeviceID, CreatedAt: in.At,
		}); err != nil {
			return err
		}
	}
	return nil
}
