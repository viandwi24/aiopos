package fnbtables

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/fnbtables/store"
)

// TableReader serves the sync entity fnb_table: the tables of the device's outlet with the open bills
// on them. A device pulls it, so the floor plan works offline and other tablets' bills show up.
func TableReader() syncapi.Reader { return tableReader{} }

type tableReader struct{}

type billData struct {
	OrderID uuid.UUID `json:"order_id"`
	Role    string    `json:"role"`
}

type tableData struct {
	ID       uuid.UUID  `json:"id"`
	OutletID uuid.UUID  `json:"outlet_id"`
	AreaID   *uuid.UUID `json:"area_id"`
	AreaName *string    `json:"area_name"`
	Name     string     `json:"name"`
	Seats    *int       `json:"seats"`
	Sort     int        `json:"sort"`
	Status   string     `json:"status"`
	Bills    []billData `json:"bills"`
}

type rowFields struct {
	area     uuid.NullUUID
	areaName pgtype.Text
	name     string
	seats    pgtype.Int4
	sort     int32
	bills    []byte
}

func encode(id, outlet uuid.UUID, r rowFields) (json.RawMessage, error) {
	bills, err := parseBills(r.bills)
	if err != nil {
		return nil, err
	}
	d := tableData{
		ID: id, OutletID: outlet, AreaID: uuidPtr(r.area), AreaName: textPtr(r.areaName), Name: r.name,
		Seats: intPtr(r.seats), Sort: int(r.sort), Status: "free", Bills: make([]billData, 0, len(bills)),
	}
	for _, b := range bills {
		d.Bills = append(d.Bills, billData{OrderID: b.OrderID, Role: b.Role})
	}
	if len(d.Bills) > 0 {
		d.Status = "occupied"
	}
	return json.Marshal(d)
}

func (tableReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).ReadTables(ctx, store.ReadTablesParams{BusinessID: d.BusinessID, OutletID: d.OutletID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		if r.ArchivedAt != nil {
			continue // gone for the device
		}
		raw, err := encode(r.ID, r.OutletID, rowFields{r.AreaID, r.AreaName, r.Name, r.Seats, r.Sort, r.Bills})
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (tableReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).SnapshotTables(ctx, store.SnapshotTablesParams{BusinessID: d.BusinessID, OutletID: d.OutletID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := encode(r.ID, r.OutletID, rowFields{r.AreaID, r.AreaName, r.Name, r.Seats, r.Sort, r.Bills})
		if err != nil {
			return nil, err
		}
		out = append(out, syncapi.Item{ID: r.ID, Data: raw})
	}
	return out, nil
}
