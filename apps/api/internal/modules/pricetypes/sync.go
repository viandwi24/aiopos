package pricetypes

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/pricetypes/store"
)

// What devices pull (the module's three entities). The data is small and not secret: names, prices a cashier
// already sees, and which customer has which type. Entities are served to every device; whether the module is
// on decides what the app shows.

// DeviceType is the "price_type" entity.
type DeviceType struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Sort int32     `json:"sort"`
}

// DevicePrice is the "price_type_price" entity.
type DevicePrice struct {
	ID        uuid.UUID `json:"id"`
	TypeID    uuid.UUID `json:"type_id"`
	VariantID uuid.UUID `json:"variant_id"`
	Price     int64     `json:"price"`
}

// DeviceCustomer is the "price_type_customer" entity; its id is the customer id.
type DeviceCustomer struct {
	ID     uuid.UUID  `json:"id"`
	TypeID *uuid.UUID `json:"type_id"`
}

func nullPtr(v uuid.NullUUID) *uuid.UUID {
	if !v.Valid {
		return nil
	}
	id := v.UUID
	return &id
}

// TypeReader serves "price_type".
func TypeReader() syncapi.Reader { return typeReader{} }

type typeReader struct{}

func (typeReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).DeviceTypesByID(ctx, store.DeviceTypesByIDParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		if r.ArchivedAt != nil {
			continue // archived: gone for the device
		}
		raw, err := json.Marshal(DeviceType{ID: r.ID, Name: r.Name, Sort: r.Sort})
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (typeReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).DeviceTypes(ctx, store.DeviceTypesParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceType{ID: r.ID, Name: r.Name, Sort: r.Sort})
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.ID, Data: raw})
	}
	return items, nil
}

// PriceReader serves "price_type_price".
func PriceReader() syncapi.Reader { return priceReader{} }

type priceReader struct{}

func (priceReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).DevicePricesByID(ctx, store.DevicePricesByIDParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		if r.ArchivedAt != nil {
			continue
		}
		raw, err := json.Marshal(DevicePrice{ID: r.ID, TypeID: r.TypeID, VariantID: r.VariantID, Price: r.Price})
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (priceReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).DevicePrices(ctx, store.DevicePricesParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DevicePrice{ID: r.ID, TypeID: r.TypeID, VariantID: r.VariantID, Price: r.Price})
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.ID, Data: raw})
	}
	return items, nil
}

// CustomerReader serves "price_type_customer": the type of every customer that has one. A customer whose type was
// removed still has its row, so a pull of that id says "no type".
func CustomerReader() syncapi.Reader { return customerReader{} }

type customerReader struct{}

func (customerReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).DeviceCustomerTypesByID(ctx, store.DeviceCustomerTypesByIDParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceCustomer{ID: r.CustomerID, TypeID: nullPtr(r.TypeID)})
		if err != nil {
			return nil, err
		}
		out[r.CustomerID] = raw
	}
	return out, nil
}

func (customerReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).DeviceCustomerTypes(ctx, store.DeviceCustomerTypesParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceCustomer{ID: r.CustomerID, TypeID: nullPtr(r.TypeID)})
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.CustomerID, Data: raw})
	}
	return items, nil
}
