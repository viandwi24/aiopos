package imei

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/imei/store"
)

// DeviceVariant is the "imei_variant" entity: a serialized variant; its id is the variant id.
type DeviceVariant struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
}

// DeviceUnit is the "imei_unit" entity: a unit the device's outlet may sell; its id is the unit id.
type DeviceUnit struct {
	ID        uuid.UUID `json:"id"`
	VariantID uuid.UUID `json:"variant_id"`
	Serial    string    `json:"serial"`
}

// VariantReader serves "imei_variant": every variant flagged serialized (not archived).
func VariantReader() syncapi.Reader { return variantReader{} }

type variantReader struct{}

func (variantReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).DeviceVariantsByID(ctx, store.DeviceVariantsByIDParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceVariant{ID: r.VariantID, Kind: r.Kind})
		if err != nil {
			return nil, err
		}
		out[r.VariantID] = raw
	}
	return out, nil
}

func (variantReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).DeviceVariants(ctx, store.DeviceVariantsParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("device imei variants: %w", err)
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceVariant{ID: r.VariantID, Kind: r.Kind})
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.VariantID, Data: raw})
	}
	return items, nil
}

// UnitReader serves "imei_unit": the units of the device's outlet that can still be sold. A unit that was sold is
// missing from the answer, so the device drops it.
func UnitReader() syncapi.Reader { return unitReader{} }

type unitReader struct{}

func (unitReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).DeviceUnitsByID(ctx, store.DeviceUnitsByIDParams{BusinessID: d.BusinessID, OutletID: d.OutletID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceUnit{ID: r.ID, VariantID: r.VariantID, Serial: r.Serial})
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (unitReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).DeviceUnits(ctx, store.DeviceUnitsParams{BusinessID: d.BusinessID, OutletID: d.OutletID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("device imei units: %w", err)
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceUnit{ID: r.ID, VariantID: r.VariantID, Serial: r.Serial})
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.ID, Data: raw})
	}
	return items, nil
}
