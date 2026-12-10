package fnbtables

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/fnbtables/api"
	"pos/api/internal/modules/fnbtables/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// SetHandler is the handler to register for api.MutationSet (cmd/api/modules.go). modules says whether
// the module is on for the business of the device.
func SetHandler(modules platform.Modules) syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		return setTables(ctx, tx, modules, d, m)
	})
}

// setIn is the fnb.tables.set payload: the tables an open bill sits on. The first is where the guests
// are seated, the others are joined to it ("gabung"). An empty list takes the bill off every table.
// The list is the whole truth, so a resend or two devices saying the same thing change nothing.
type setIn struct {
	OrderID  uuid.UUID   `json:"order_id"`
	TableIDs []uuid.UUID `json:"table_ids"`
}

func reject(code, title, format string, args ...any) error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

func setTables(ctx context.Context, tx pgx.Tx, modules platform.Modules, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in setIn
	if err := json.Unmarshal(m.Payload, &in); err != nil || in.OrderID == uuid.Nil {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "Payload bukan JSON fnb.tables.set yang benar (order_id wajib).")
	}
	if len(in.TableIDs) > api.MaxTablesPerBill {
		return syncapi.Verdict{}, reject(api.RejectTooMany, "Terlalu banyak meja", "Satu tagihan paling banyak %d meja.", api.MaxTablesPerBill)
	}
	want := make([]uuid.UUID, 0, len(in.TableIDs))
	for _, id := range in.TableIDs {
		if id == uuid.Nil {
			return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tidak valid", "table_ids memuat id kosong.")
		}
		if !slices.Contains(want, id) {
			want = append(want, id)
		}
	}

	keys, err := modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !keys[api.Key] {
		return syncapi.Verdict{}, reject(api.RejectModuleOff, "Modul belum aktif", "Modul Meja tidak menyala di usaha ini.")
	}

	q := store.New(tx)
	actor, err := q.GetMember(ctx, store.GetMemberParams{BusinessID: d.BusinessID, ID: m.ActorID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectUnknownActor, "Kasir bukan anggota usaha ini", "actor_id %s tidak dikenal di usaha ini.", m.ActorID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	// A disabled member, or one who does not work at this outlet, may not move tables even with the permission.
	if actor.Status != "active" || !actor.OutletOk.Valid || !actor.OutletOk.Bool {
		return syncapi.Verdict{}, reject(api.RejectNotAllowed, "Tidak punya izin", "Pelaku tidak aktif atau bukan staf outlet ini.")
	}
	perms := auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove)
	if !perms.Has(auth.Permission(api.PermMoveOrder)) {
		return syncapi.Verdict{}, reject(api.RejectNotAllowed, "Tidak punya izin", "Pelaku tidak boleh memindahkan meja (izin %s).", api.PermMoveOrder)
	}

	o, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: d.BusinessID, ID: in.OrderID})
	if errors.Is(err, pgx.ErrNoRows) {
		return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan tidak dikenal", "Pesanan %s belum ada di server.", in.OrderID)
	}
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if o.OutletID != d.OutletID {
		return syncapi.Verdict{}, reject(api.RejectWrongScope, "Pesanan outlet lain", "Pesanan %s milik outlet lain.", in.OrderID)
	}
	if o.Status != "open" {
		return syncapi.Verdict{}, reject(api.RejectOrderNotOpen, "Tagihan sudah ditutup", "Tagihan %s tidak terbuka lagi.", in.OrderID)
	}
	for _, id := range want {
		t, err := q.GetTable(ctx, store.GetTableParams{BusinessID: d.BusinessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (t.ArchivedAt != nil || t.OutletID != d.OutletID)) {
			return syncapi.Verdict{}, reject(api.RejectUnknownTable, "Meja tidak dikenal", "Meja %s tidak ada di outlet ini.", id)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
	}

	live, err := q.LiveLinksOfOrder(ctx, store.LiveLinksOfOrderParams{BusinessID: d.BusinessID, OrderID: in.OrderID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	have := map[uuid.UUID]string{}
	for _, l := range live {
		have[l.TableID] = l.Role
	}
	changed := []uuid.UUID{}
	for table, role := range have {
		if slices.Contains(want, table) {
			continue
		}
		reason := "separated"
		if role == api.RoleMain {
			reason = "moved"
		}
		if _, err := q.ReleaseLink(ctx, store.ReleaseLinkParams{BusinessID: d.BusinessID, OrderID: in.OrderID, TableID: table, Reason: text(reason)}); err != nil {
			return syncapi.Verdict{}, err
		}
		changed = append(changed, table)
	}
	for i, table := range want {
		role := api.RoleJoined
		if i == 0 {
			role = api.RoleMain
		}
		switch cur, ok := have[table]; {
		case !ok:
			id, err := uuid.NewV7()
			if err != nil {
				return syncapi.Verdict{}, err
			}
			if _, err := q.InsertLink(ctx, store.InsertLinkParams{ID: id, BusinessID: d.BusinessID, OrderID: in.OrderID, TableID: table, Role: role, AssignedBy: nullUUID(m.ActorID)}); err != nil {
				return syncapi.Verdict{}, err
			}
			changed = append(changed, table)
		case cur != role:
			if err := q.SetLinkRole(ctx, store.SetLinkRoleParams{BusinessID: d.BusinessID, OrderID: in.OrderID, TableID: table, Role: role}); err != nil {
				return syncapi.Verdict{}, err
			}
			changed = append(changed, table)
		}
	}
	if len(changed) == 0 {
		return syncapi.Verdict{}, nil
	}
	if err := touch(ctx, tx, d.BusinessID, nullUUID(m.ActorID), nullUUID(d.ID), changed...); err != nil {
		return syncapi.Verdict{}, err
	}
	return syncapi.Verdict{}, announce(ctx, tx, d.BusinessID, nullUUID(m.ActorID), nullUUID(d.ID), changed...)
}
