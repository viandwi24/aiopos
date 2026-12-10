package payments

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/payments/store"
	syncapi "pos/api/internal/core/sync/api"
)

// DeviceMethod is the "payment_method" entity as a tablet receives it: what the pay screen shows,
// in Sort order. Code is what the tablet writes in payments.method_code; Kind tells it how to take
// the payment (cash: tendered and change; manual: amount and an optional reference; qris: online).
type DeviceMethod struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
	Kind string    `json:"kind"`
	Sort int32     `json:"sort"`
}

// MethodReader serves the "payment_method" entity to sync: the enabled methods of the business.
// A disabled method is missing from the result, which sync sends as archive.
func MethodReader() syncapi.Reader { return methodReader{} }

type methodReader struct{}

func (methodReader) enabled(ctx context.Context, tx pgx.Tx, d syncapi.Device) ([]syncapi.Item, error) {
	rows, err := store.New(tx).EnabledMethods(ctx, d.BusinessID)
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceMethod{ID: r.ID, Code: r.Code, Name: r.Name, Kind: r.Kind, Sort: r.Sort})
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.ID, Data: raw})
	}
	return items, nil
}

func (r methodReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	items, err := r.enabled(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	want := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	out := map[uuid.UUID]json.RawMessage{}
	for _, it := range items {
		if want[it.ID] {
			out[it.ID] = it.Data
		}
	}
	return out, nil
}

func (r methodReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	items, err := r.enabled(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID.String() < items[j].ID.String() })
	var out []syncapi.Item
	for _, it := range items {
		if it.ID.String() > after.String() {
			out = append(out, it)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
