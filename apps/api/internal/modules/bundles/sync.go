package bundles

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/bundles/store"
)

// DeviceComponent is one component inside DeviceBundle.
type DeviceComponent struct {
	VariantID uuid.UUID `json:"variant_id"`
	Qty       int32     `json:"qty"`
}

// DeviceBundle is the "bundle" entity: the components of one bundle product; its id is the product id. A device does
// not need it to sell (a bundle is one product with one price); it lets the cashier show what a bundle holds. No cost,
// no stock.
type DeviceBundle struct {
	ID         uuid.UUID         `json:"id"`
	Components []DeviceComponent `json:"components"`
}

// BundleReader serves "bundle": every live bundle product.
func BundleReader() syncapi.Reader { return bundleReader{} }

type bundleReader struct{}

func deviceBundles(ctx context.Context, q *store.Queries, businessID uuid.UUID, order []uuid.UUID) ([]syncapi.Item, error) {
	rows, err := q.DeviceItems(ctx, store.DeviceItemsParams{BusinessID: businessID, Ids: order})
	if err != nil {
		return nil, fmt.Errorf("bundle items: %w", err)
	}
	by := map[uuid.UUID][]DeviceComponent{}
	for _, r := range rows {
		by[r.ProductID] = append(by[r.ProductID], DeviceComponent{VariantID: r.ComponentVariantID, Qty: r.Qty})
	}
	items := make([]syncapi.Item, 0, len(order))
	for _, id := range order {
		comps := by[id]
		if comps == nil {
			comps = []DeviceComponent{}
		}
		raw, err := json.Marshal(DeviceBundle{ID: id, Components: comps})
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: id, Data: raw})
	}
	return items, nil
}

func (bundleReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	q := store.New(tx)
	rows, err := q.DeviceBundlesByID(ctx, store.DeviceBundlesByIDParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	order := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		if r.ArchivedAt != nil {
			continue // removed: gone for the device
		}
		order = append(order, r.ProductID)
	}
	items, err := deviceBundles(ctx, q, d.BusinessID, order)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(items))
	for _, it := range items {
		out[it.ID] = it.Data
	}
	return out, nil
}

func (bundleReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	q := store.New(tx)
	rows, err := q.DeviceBundles(ctx, store.DeviceBundlesParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("device bundles: %w", err)
	}
	return deviceBundles(ctx, q, d.BusinessID, rows)
}
