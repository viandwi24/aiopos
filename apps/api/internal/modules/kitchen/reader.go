package kitchen

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/kitchen/store"
)

// TicketReader serves api.EntityTicket to devices: the live tickets (new, ready) of the device's
// outlet. A ticket that is done or cancelled is missing from the result, which sync sends as archive.
func TicketReader() syncapi.Reader { return ticketReader{} }

type ticketReader struct{}

type ticketLine struct {
	OrderLineID uuid.UUID `json:"order_line_id"`
	Name        string    `json:"name"`
	Qty         string    `json:"qty"`
	Note        string    `json:"note"`
	Options     string    `json:"options"`
}

type ticketData struct {
	ID          uuid.UUID    `json:"id"`
	StationID   uuid.UUID    `json:"station_id"`
	OrderID     uuid.UUID    `json:"order_id"`
	OrderNumber string       `json:"order_number"`
	Label       string       `json:"label"`
	OrderType   string       `json:"order_type"`
	Status      string       `json:"status"`
	Resend      bool         `json:"resend"`
	CreatedAt   time.Time    `json:"created_at"`
	ReadyAt     *time.Time   `json:"ready_at"`
	Lines       []ticketLine `json:"lines"`
}

func (ticketReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	q := store.New(tx)
	rows, err := q.ReadTickets(ctx, store.ReadTicketsParams{BusinessID: d.BusinessID, OutletID: d.OutletID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ticketIDs := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ticketIDs[i] = r.ID
	}
	lines, err := q.TicketLines(ctx, store.TicketLinesParams{BusinessID: d.BusinessID, TicketIds: ticketIDs})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		data := ticketData{
			ID: r.ID, StationID: r.StationID, OrderID: r.OrderID, OrderNumber: r.OrderNumber, Label: r.Label.String,
			OrderType: r.OrderType.String, Status: r.Status, Resend: r.Resend, CreatedAt: r.CreatedAt.UTC(), ReadyAt: utc(r.ReadyAt),
			Lines: []ticketLine{},
		}
		for _, l := range lines {
			if l.TicketID == r.ID {
				data.Lines = append(data.Lines, ticketLine{OrderLineID: l.OrderLineID, Name: l.Name, Qty: l.Qty, Note: l.Note.String, Options: l.Options.String})
			}
		}
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		out[r.ID] = b
	}
	return out, nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func (r ticketReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	ids, err := store.New(tx).SnapshotTicketIDs(ctx, store.SnapshotTicketIDsParams{BusinessID: d.BusinessID, OutletID: d.OutletID, After: after, Lim: int32(limit)})
	if err != nil {
		return nil, err
	}
	return items(ids, func() (map[uuid.UUID]json.RawMessage, error) { return r.Read(ctx, tx, d, ids) })
}

// StationReader serves api.EntityStation to devices: the active stations with their categories.
func StationReader() syncapi.Reader { return stationReader{} }

type stationReader struct{}

type stationData struct {
	ID           uuid.UUID   `json:"id"`
	Name         string      `json:"name"`
	PrinterName  string      `json:"printer_name"`
	AutoPrint    bool        `json:"auto_print"`
	LateAfterMin int32       `json:"late_after_min"`
	IsDefault    bool        `json:"is_default"`
	Sort         int32       `json:"sort"`
	CategoryIDs  []uuid.UUID `json:"category_ids"`
}

func (stationReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	q := store.New(tx)
	rows, err := q.ReadStations(ctx, store.ReadStationsParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	cats, err := q.StationCategories(ctx, d.BusinessID)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		data := stationData{
			ID: r.ID, Name: r.Name, PrinterName: r.PrinterName.String, AutoPrint: r.AutoPrint,
			LateAfterMin: r.LateAfterMin, IsDefault: r.IsDefault, Sort: r.Sort, CategoryIDs: []uuid.UUID{},
		}
		for _, c := range cats {
			if c.StationID == r.ID {
				data.CategoryIDs = append(data.CategoryIDs, c.CategoryID)
			}
		}
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		out[r.ID] = b
	}
	return out, nil
}

func (r stationReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	ids, err := store.New(tx).SnapshotStationIDs(ctx, store.SnapshotStationIDsParams{BusinessID: d.BusinessID, After: after, Lim: int32(limit)})
	if err != nil {
		return nil, err
	}
	return items(ids, func() (map[uuid.UUID]json.RawMessage, error) { return r.Read(ctx, tx, d, ids) })
}

func items(ids []uuid.UUID, read func() (map[uuid.UUID]json.RawMessage, error)) ([]syncapi.Item, error) {
	if len(ids) == 0 {
		return []syncapi.Item{}, nil
	}
	data, err := read()
	if err != nil {
		return nil, err
	}
	out := make([]syncapi.Item, 0, len(ids))
	for _, id := range ids {
		if b, ok := data[id]; ok {
			out = append(out, syncapi.Item{ID: id, Data: b})
		}
	}
	return out, nil
}
