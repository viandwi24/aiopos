package kitchen

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/kitchen/api"
	"pos/api/internal/modules/kitchen/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

// rank orders the statuses a ticket moves through; a device that is behind never moves a ticket back
// (the one exception is "Batal siap", handled in ticketStatus).
func rank(status string) int {
	switch status {
	case api.StatusNew:
		return 0
	case api.StatusReady:
		return 1
	case api.StatusDone:
		return 2
	}
	return 3 // cancelled
}

// Handlers are the sync mutation handlers of the module. modules says whether the module is on.
type Handlers struct{ modules platform.Modules }

// NewHandlers returns the handlers main registers with core/sync.
func NewHandlers(modules platform.Modules) *Handlers { return &Handlers{modules: modules} }

// TicketStatus is the handler of api.MutationTicketStatus: {ticket_id, status}.
func (h *Handlers) TicketStatus() syncapi.Handler { return syncapi.HandlerFunc(h.ticketStatus) }

// Resend is the handler of api.MutationResend: {ticket_id, order_line_id, station_id?}.
func (h *Handlers) Resend() syncapi.Handler { return syncapi.HandlerFunc(h.resend) }

type statusIn struct {
	TicketID uuid.UUID `json:"ticket_id"`
	Status   string    `json:"status"`
}

type resendIn struct {
	TicketID    uuid.UUID  `json:"ticket_id"`
	OrderLineID uuid.UUID  `json:"order_line_id"`
	StationID   *uuid.UUID `json:"station_id"`
}

// guard checks what both mutations need: the module is on and the actor belongs to the business.
func (h *Handlers) guard(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) error {
	on, err := h.modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
	if err != nil {
		return err
	}
	if !on[api.Key] {
		return reject(api.RejectNotActive, "Modul dapur belum aktif", "Nyalakan modul Layar dapur lebih dulu.")
	}
	ok, err := store.New(tx).IsMember(ctx, store.IsMemberParams{BusinessID: d.BusinessID, ID: m.ActorID})
	if err != nil {
		return err
	}
	if !ok {
		return reject(api.RejectUnknownActor, "Pelaku bukan anggota usaha ini", "actor_id %s tidak dikenal di usaha ini.", m.ActorID)
	}
	return nil
}

// when is the time of the mutation on the device, never in the future.
func when(m syncapi.Mutation) time.Time {
	at := m.CreatedAt.UTC()
	if at.IsZero() || at.After(time.Now()) {
		return time.Now().UTC()
	}
	return at
}

func cause(d syncapi.Device, m syncapi.Mutation, at time.Time) events.Event {
	return events.Event{
		BusinessID: d.BusinessID, DeviceID: uuid.NullUUID{UUID: d.ID, Valid: true},
		ActorID: uuid.NullUUID{UUID: m.ActorID, Valid: true}, OccurredAt: at,
	}
}

func (h *Handlers) ticketStatus(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in statusIn
	if err := json.Unmarshal(m.Payload, &in); err != nil || in.TicketID == uuid.Nil ||
		(in.Status != api.StatusNew && in.Status != api.StatusReady && in.Status != api.StatusDone) {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi mutasi dapur tidak valid", "ticket_id dan status (new, ready, done) wajib.")
	}
	if err := h.guard(ctx, tx, d, m); err != nil {
		return syncapi.Verdict{}, err
	}
	q := store.New(tx)
	t, err := q.LockTicket(ctx, store.LockTicketParams{BusinessID: d.BusinessID, ID: in.TicketID})
	// A device works the tickets of its own outlet; another outlet's ticket is as good as unknown to it.
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && t.OutletID != d.OutletID) {
		return syncapi.Verdict{}, reject(api.RejectUnknownTicket, "Tiket tidak dikenal", "Tiket %s tidak ada di outlet ini.", in.TicketID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	// The same status again, a status behind the stored one, or a cancelled ticket: nothing to do.
	// "Batal siap" (ready back to new) is the one step back, and only from ready.
	back := in.Status == api.StatusNew && t.Status == api.StatusReady
	if t.Status == api.StatusCancelled || (!back && rank(in.Status) <= rank(t.Status)) {
		return syncapi.Verdict{}, nil
	}
	at := when(m)
	if err := q.SetTicketStatus(ctx, store.SetTicketStatusParams{BusinessID: d.BusinessID, ID: in.TicketID, Status: in.Status, At: at}); err != nil {
		return syncapi.Verdict{}, err
	}
	if in.Status == api.StatusReady {
		return syncapi.Verdict{}, announceReady(ctx, tx, d, cause(d, m, at), t.OrderID, t.StationID, in.TicketID)
	}
	return syncapi.Verdict{}, nil
}

// announceReady tells the core that a ticket is ready, and that the whole order is when no live
// ticket of it is still new.
func announceReady(ctx context.Context, tx pgx.Tx, d syncapi.Device, c events.Event, orderID, stationID, ticketID uuid.UUID) error {
	if err := announce(ctx, tx, c, api.EventLineReady, map[string]any{"order_id": orderID, "ticket_id": ticketID, "station_id": stationID}, d.OutletID); err != nil {
		return err
	}
	statuses, err := store.New(tx).OrderTicketStatuses(ctx, store.OrderTicketStatusesParams{BusinessID: d.BusinessID, OrderID: orderID})
	if err != nil {
		return err
	}
	for _, s := range statuses {
		if s == api.StatusNew {
			return nil
		}
	}
	return announce(ctx, tx, c, api.EventOrderReady, map[string]any{"order_id": orderID}, d.OutletID)
}

func (h *Handlers) resend(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in resendIn
	if err := json.Unmarshal(m.Payload, &in); err != nil || in.TicketID == uuid.Nil || in.OrderLineID == uuid.Nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi mutasi dapur tidak valid", "ticket_id dan order_line_id wajib.")
	}
	if err := h.guard(ctx, tx, d, m); err != nil {
		return syncapi.Verdict{}, err
	}
	q := store.New(tx)
	line, err := q.GetLine(ctx, store.GetLineParams{BusinessID: d.BusinessID, ID: in.OrderLineID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && line.Status != "active") {
		return syncapi.Verdict{}, reject(api.RejectUnknownLine, "Baris tidak dikenal", "Baris %s tidak ada atau sudah dibatalkan.", in.OrderLineID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	order, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: d.BusinessID, ID: line.OrderID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if order.OutletID != d.OutletID {
		return syncapi.Verdict{}, reject(api.RejectUnknownLine, "Baris tidak dikenal", "Baris %s tidak ada di outlet ini.", in.OrderLineID)
	}
	route, err := newRouter(ctx, q, d.BusinessID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	sid := route.station(line.CategoryID)
	if in.StationID != nil {
		if st, err := q.GetStation(ctx, store.GetStationParams{BusinessID: d.BusinessID, ID: *in.StationID}); err == nil && st.ArchivedAt == nil {
			sid = *in.StationID
		}
	}
	at := when(m)
	n, err := q.InsertTicket(ctx, store.InsertTicketParams{
		ID: in.TicketID, BusinessID: d.BusinessID, OutletID: order.OutletID, StationID: sid, OrderID: order.ID,
		OrderNumber: order.Number, Label: order.Label, OrderType: order.OrderType, Resend: true, CreatedAt: at,
	})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if n == 0 {
		return syncapi.Verdict{}, nil // the same mutation arrived again
	}
	name := line.ProductName
	if strings.TrimSpace(line.VariantName) != "" {
		name += " " + line.VariantName
	}
	if err := q.InsertTicketLine(ctx, store.InsertTicketLineParams{
		ID: derive("line", in.TicketID.String(), line.ID.String()), BusinessID: d.BusinessID, TicketID: in.TicketID, OrderLineID: line.ID,
		Name: name, Qty: line.Qty, Note: line.Note, Options: text(line.Options), Resend: true,
	}); err != nil {
		return syncapi.Verdict{}, err
	}
	return syncapi.Verdict{}, announce(ctx, tx, cause(d, m, at), api.EventSentToKitchen, map[string]any{
		"order_id": order.ID, "ticket_id": in.TicketID, "station_id": sid, "lines": 1, "resend": true,
	}, order.OutletID)
}
