package units

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/units/api"
	"pos/api/internal/modules/units/store"
)

// DeviceTier is one tier inside DeviceUnit and DeviceVariant.
type DeviceTier struct {
	MinQtyMilli int64 `json:"min_qty_milli"`
	Price       int64 `json:"price"`
}

// DeviceUnit is one extra unit inside DeviceVariant.
type DeviceUnit struct {
	ID          uuid.UUID    `json:"id"`
	Name        string       `json:"name"`
	FactorMilli int64        `json:"factor_milli"`
	Price       int64        `json:"price"`
	Barcode     *string      `json:"barcode"`
	Tiers       []DeviceTier `json:"tiers"`
}

// DeviceVariant is the "variant_units" entity: the units of one variant; its id is the variant id.
type DeviceVariant struct {
	ID        uuid.UUID    `json:"id"`
	BaseUnit  string       `json:"base_unit"`
	BaseTiers []DeviceTier `json:"base_tiers"`
	Units     []DeviceUnit `json:"units"`
}

func deviceTiers(in []api.Tier) []DeviceTier {
	out := make([]DeviceTier, 0, len(in))
	for _, t := range in {
		out = append(out, DeviceTier{MinQtyMilli: t.MinQtyMilli, Price: t.Price})
	}
	return out
}

// VariantReader serves "variant_units": every variant that has a unit setup (not archived).
func VariantReader() syncapi.Reader { return variantReader{} }

type variantReader struct{}

// deviceVariants builds the entity of each variant for one outlet: an extra unit with a price at that outlet carries
// the outlet's price (the cashier then needs no outlet logic of its own); tiers are the unit's own.
func deviceVariants(ctx context.Context, q *store.Queries, businessID, outletID uuid.UUID, bases map[uuid.UUID]string, order []uuid.UUID) ([]syncapi.Item, error) {
	conf, err := loadConfigs(ctx, q, businessID, order)
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(order))
	for _, id := range order {
		c := conf[id]
		v := DeviceVariant{ID: id, BaseUnit: bases[id], BaseTiers: deviceTiers(c.BaseTiers), Units: make([]DeviceUnit, 0, len(c.Units))}
		for _, u := range c.Units {
			price := u.Price
			for _, op := range u.OutletPrices {
				if op.OutletID == outletID {
					price = op.Price
				}
			}
			v.Units = append(v.Units, DeviceUnit{ID: u.ID, Name: u.Name, FactorMilli: u.FactorMilli, Price: price, Barcode: u.Barcode, Tiers: deviceTiers(u.Tiers)})
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: id, Data: raw})
	}
	return items, nil
}

func (variantReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	q := store.New(tx)
	rows, err := q.DeviceVariantsByID(ctx, store.DeviceVariantsByIDParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	bases := map[uuid.UUID]string{}
	order := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		if r.ArchivedAt != nil {
			continue // removed: gone for the device
		}
		bases[r.VariantID] = r.BaseUnit
		order = append(order, r.VariantID)
	}
	items, err := deviceVariants(ctx, q, d.BusinessID, d.OutletID, bases, order)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(items))
	for _, it := range items {
		out[it.ID] = it.Data
	}
	return out, nil
}

func (variantReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	q := store.New(tx)
	rows, err := q.DeviceVariants(ctx, store.DeviceVariantsParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("device variants: %w", err)
	}
	bases := map[uuid.UUID]string{}
	order := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		bases[r.VariantID] = r.BaseUnit
		order = append(order, r.VariantID)
	}
	return deviceVariants(ctx, q, d.BusinessID, d.OutletID, bases, order)
}
