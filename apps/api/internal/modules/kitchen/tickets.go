package kitchen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/kitchen/api"
	"pos/api/internal/modules/kitchen/store"
	"pos/api/internal/platform/events"
)

// idSpace is the namespace of the ids this module derives, so the same event always gives the same
// ticket and a replay finds the rows it already wrote (idempotency without a lookup table).
var idSpace = uuid.MustParse("6f1d2a3c-8b4e-5f70-9a1b-2c3d4e5f6a7b")

func derive(parts ...string) uuid.UUID {
	name := ""
	for _, p := range parts {
		name += p + "|"
	}
	return uuid.NewSHA1(idSpace, []byte(name))
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

type orderEvent struct {
	OrderID uuid.UUID `json:"order_id"`
}

// handleOrder makes the tickets of an order that was saved open, got more lines, or was paid.
func handleOrder(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p orderEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.OrderID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa order_id", ev.Type, ev.ID)
	}
	_, err := ticketize(ctx, tx, ev.BusinessID, p.OrderID, ev.ID.String(), ev.OccurredAt, ev)
	return err
}

// handleVoided closes the live tickets of a voided order.
func handleVoided(ctx context.Context, tx pgx.Tx, ev events.Event) error {
	var p orderEvent
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.OrderID == uuid.Nil {
		return fmt.Errorf("%s %s: payload tanpa order_id", ev.Type, ev.ID)
	}
	_, err := store.New(tx).CancelTicketsOfOrder(ctx, store.CancelTicketsOfOrderParams{BusinessID: ev.BusinessID, OrderID: p.OrderID})
	return err
}

// ticketize puts every active line of the order that is in no ticket yet into one ticket per station.
// seed makes the ticket ids: the event id, so a replayed event finds its own tickets. It returns the
// ids of the tickets it made.
func ticketize(ctx context.Context, tx pgx.Tx, businessID, orderID uuid.UUID, seed string, at time.Time, cause events.Event) ([]uuid.UUID, error) {
	q := store.New(tx)
	order, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: businessID, ID: orderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("kitchen order %s: %w", orderID, err)
	}
	lines, err := q.UnticketedLines(ctx, store.UnticketedLinesParams{BusinessID: businessID, OrderID: orderID})
	if err != nil {
		return nil, fmt.Errorf("kitchen lines of %s: %w", orderID, err)
	}
	if len(lines) == 0 {
		return nil, nil
	}
	route, err := newRouter(ctx, q, businessID)
	if err != nil {
		return nil, err
	}
	byStation := map[uuid.UUID][]store.UnticketedLinesRow{}
	var stationOrder []uuid.UUID
	for _, l := range lines {
		sid := route.station(l.CategoryID)
		if _, seen := byStation[sid]; !seen {
			stationOrder = append(stationOrder, sid)
		}
		byStation[sid] = append(byStation[sid], l)
	}
	var made []uuid.UUID
	for _, sid := range stationOrder {
		ticketID := derive("ticket", seed, sid.String())
		n, err := q.InsertTicket(ctx, store.InsertTicketParams{
			ID: ticketID, BusinessID: businessID, OutletID: order.OutletID, StationID: sid, OrderID: orderID,
			OrderNumber: order.Number, Label: order.Label, OrderType: order.OrderType, CreatedAt: at.UTC(),
		})
		if err != nil {
			return nil, fmt.Errorf("kitchen ticket %s: %w", ticketID, err)
		}
		if n == 0 {
			continue // this event made it before
		}
		for _, l := range byStation[sid] {
			name := l.ProductName
			if l.VariantName != "" {
				name += " " + l.VariantName
			}
			if err := q.InsertTicketLine(ctx, store.InsertTicketLineParams{
				ID: derive("line", ticketID.String(), l.ID.String()), BusinessID: businessID, TicketID: ticketID, OrderLineID: l.ID,
				Name: name, Qty: l.Qty, Note: l.Note, Options: text(l.Options),
			}); err != nil {
				return nil, fmt.Errorf("kitchen ticket line %s: %w", l.ID, err)
			}
		}
		made = append(made, ticketID)
		if err := announce(ctx, tx, cause, api.EventSentToKitchen, map[string]any{
			"order_id": orderID, "ticket_id": ticketID, "station_id": sid, "lines": len(byStation[sid]),
		}, order.OutletID); err != nil {
			return nil, err
		}
	}
	return made, nil
}

// router maps a category to a station. A category nobody mapped goes to the default station; a
// business with no station yet gets "Dapur" the first time (spec principle 2).
type router struct {
	byCategory map[uuid.UUID]uuid.UUID
	fallback   uuid.UUID
}

func newRouter(ctx context.Context, q *store.Queries, businessID uuid.UUID) (*router, error) {
	r := &router{byCategory: map[uuid.UUID]uuid.UUID{}}
	rows, err := q.StationCategories(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("kitchen station map: %w", err)
	}
	for _, m := range rows {
		r.byCategory[m.CategoryID] = m.StationID
	}
	def, err := q.DefaultStation(ctx, businessID)
	switch {
	case err == nil:
		r.fallback = def
	case errors.Is(err, pgx.ErrNoRows):
		stations, err := q.ListStations(ctx, businessID)
		if err != nil {
			return nil, err
		}
		if len(stations) > 0 { // stations exist but none is flagged: the first one takes the rest
			r.fallback = stations[0].ID
			break
		}
		id := derive("default-station", businessID.String())
		if err := q.InsertStation(ctx, store.InsertStationParams{
			ID: id, BusinessID: businessID, Name: "Dapur", LateAfterMin: DefaultLateAfterMin, IsDefault: true,
		}); err != nil {
			return nil, fmt.Errorf("kitchen default station: %w", err)
		}
		r.fallback = id
	default:
		return nil, err
	}
	return r, nil
}

// DefaultLateAfterMin is how long a ticket may wait before the screen paints it yellow.
const DefaultLateAfterMin = 15

func (r *router) station(category uuid.NullUUID) uuid.UUID {
	if category.Valid {
		if s, ok := r.byCategory[category.UUID]; ok {
			return s
		}
	}
	return r.fallback
}

func announce(ctx context.Context, tx pgx.Tx, cause events.Event, typ string, payload map[string]any, outlet uuid.UUID) error {
	ev, err := events.New(typ, cause.BusinessID, payload)
	if err != nil {
		return err
	}
	ev.OutletID = uuid.NullUUID{UUID: outlet, Valid: true}
	ev.DeviceID, ev.ActorID = cause.DeviceID, cause.ActorID
	if !cause.OccurredAt.IsZero() {
		ev.OccurredAt = cause.OccurredAt
	}
	return events.Publish(ctx, tx, ev)
}
