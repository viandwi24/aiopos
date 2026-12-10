package devices

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/devices/api"
	"pos/api/internal/core/devices/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// The queue screen (docs/specs/device-roles.md "Layar antrean"). Which orders are waiting and in what state:
//   - kitchen tickets (module fnb.kitchen) decide when the order has any live ticket: a ticket "new" is still being
//     prepared, all live tickets "ready" means ready to take, all "done" or "cancelled" means it left the queue;
//   - the cashier's call (queue.update) decides otherwise, and always wins when it says ready or done;
//   - an order with neither is being prepared.

// Queue update statuses.
const (
	QueuePreparing = "preparing"
	QueueReady     = "ready"
	QueueDone      = "done"
)

// Rejection codes of the mutation queue.update.
const (
	rejectInvalid      = "invalid_payload"
	rejectUnknownActor = "unknown_actor"
	rejectForbidden    = "forbidden"
	rejectUnknownOrder = "unknown_order"
	rejectWrongScope   = "wrong_scope"
)

// queueEntity is the change_log entity of a manual call: it only makes the queue screens fetch again.
const queueEntity = "queue_event"

func reject(code, title, format string, args ...any) error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

type queueUpdateIn struct {
	EventID uuid.UUID `json:"event_id"`
	OrderID uuid.UUID `json:"order_id"`
	Status  string    `json:"status"`
}

// QueueUpdate is the handler to register for syncapi.MutationQueueUpdate.
func QueueUpdate() syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		var in queueUpdateIn
		if err := json.Unmarshal(m.Payload, &in); err != nil || in.EventID == uuid.Nil || in.OrderID == uuid.Nil {
			return syncapi.Verdict{}, reject(rejectInvalid, "Isi tidak valid", "Payload bukan JSON queue.update yang benar (event_id dan order_id wajib).")
		}
		switch in.Status {
		case QueuePreparing, QueueReady, QueueDone:
		default:
			return syncapi.Verdict{}, reject(rejectInvalid, "Isi tidak valid", "status harus preparing, ready, atau done.")
		}
		q := store.New(tx)
		actor, err := q.GetMemberForQueue(ctx, store.GetMemberForQueueParams{BusinessID: d.BusinessID, ID: m.ActorID, OutletID: d.OutletID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (actor.Status != "active" || !actor.OutletOk.Bool)) {
			return syncapi.Verdict{}, reject(rejectUnknownActor, "Kasir bukan anggota usaha ini", "actor_id %s tidak dikenal di outlet ini.", m.ActorID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if !auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove).Has(auth.QueueCall) {
			return syncapi.Verdict{}, reject(rejectForbidden, "Tidak punya izin", "Pelaku tidak boleh memanggil antrean (izin %s).", auth.QueueCall)
		}
		o, err := q.LockOrderForQueue(ctx, store.LockOrderForQueueParams{BusinessID: d.BusinessID, ID: in.OrderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(rejectUnknownOrder, "Pesanan tidak dikenal", "Pesanan %s tidak ada di usaha ini.", in.OrderID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if o.OutletID != d.OutletID {
			return syncapi.Verdict{}, reject(rejectWrongScope, "Pesanan outlet lain", "Pesanan %s milik outlet lain.", in.OrderID)
		}
		n, err := q.InsertQueueEvent(ctx, store.InsertQueueEventParams{
			ID: in.EventID, BusinessID: d.BusinessID, OutletID: d.OutletID, OrderID: in.OrderID,
			Status: in.Status, ActorID: m.ActorID, DeviceID: d.ID})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if n == 0 {
			return syncapi.Verdict{}, nil // the same event again
		}
		// Late in the transaction: the change_log lock is held until commit.
		return syncapi.Verdict{}, q.InsertQueueChangeLog(ctx, store.InsertQueueChangeLogParams{
			BusinessID: d.BusinessID, OutletID: uuid.NullUUID{UUID: d.OutletID, Valid: true}, EntityID: in.EventID})
	})
}

// queueNumber turns a receipt number ("KMG-K1-261206-0042") into what the screen shows ("K1-0042").
func queueNumber(number string) string {
	parts := strings.Split(number, "-")
	if len(parts) >= 4 {
		return parts[1] + "-" + parts[len(parts)-1]
	}
	return number
}

// queueStatus decides where an order stands: preparing, ready, or "" when it left the queue.
func queueStatus(manual string, ticketsNew, ticketsReady, ticketsDone int64) string {
	switch manual {
	case QueueDone:
		return ""
	case QueueReady:
		return QueueReady
	}
	if ticketsNew+ticketsReady+ticketsDone > 0 {
		switch {
		case ticketsNew > 0:
			return QueuePreparing
		case ticketsReady > 0:
			return QueueReady
		default:
			return "" // every ticket is served
		}
	}
	return QueuePreparing
}

// QueueBoard implements api.Roles.
func (s *Service) QueueBoard(ctx context.Context) (api.QueueBoard, error) {
	p, err := deviceOf(ctx)
	if err != nil {
		return api.QueueBoard{}, err
	}
	now := s.auth.Now()
	out := api.QueueBoard{Preparing: []api.QueueEntry{}, Ready: []api.QueueEntry{}, ServerTime: now}
	err = s.runner.ReadTx(ctx, p.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).QueueBoard(ctx, store.QueueBoardParams{
			BusinessID: p.BusinessID, OutletID: p.OutletID, Since: now.Add(-api.QueueWindow)})
		if err != nil {
			return err
		}
		for _, r := range rows {
			e := api.QueueEntry{Number: queueNumber(r.Number), Since: r.CreatedAt}
			switch queueStatus(r.ManualStatus, r.TicketsNew, r.TicketsReady, r.TicketsDone) {
			case QueuePreparing:
				out.Preparing = append(out.Preparing, e)
			case QueueReady:
				out.Ready = append(out.Ready, e)
			}
		}
		return nil
	})
	return out, err
}
