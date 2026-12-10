package staff

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/staff/api"
	"pos/api/internal/core/staff/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/auth"
)

// This file is how staff reach the tablet: core/sync asks the Reader for the current state of
// entity "staff" (a pull) or for a page of all of them (the first download of a new device).
//
// A tablet gets a person only when they are active, have a PIN and may work at the tablet's
// outlet. Anyone else is "gone" for that tablet, which sync turns into an archive: the tablet
// deletes the person and refuses their PIN (CORE-05 rule 6). The data carries the effective
// permissions, so the tablet needs no copy of the role matrix. Email and phone never leave the
// server.

// Reader serves the "staff" entity to sync.
func Reader() syncapi.Reader { return reader{} }

type reader struct{}

func (reader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).ListDeviceStaffByIDs(ctx, store.ListDeviceStaffByIDsParams{BusinessID: d.BusinessID, OutletID: d.OutletID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		raw, err := encode(r.ID, r.DisplayName, r.Role, r.PinHash.String, r.PinLength.Int16, r.PinUpdatedAt, r.PermissionsAdd, r.PermissionsRemove, r.DiscountLimitBp)
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (reader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).SnapshotDeviceStaff(ctx, store.SnapshotDeviceStaffParams{BusinessID: d.BusinessID, OutletID: d.OutletID, After: after, RowLimit: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := encode(r.ID, r.DisplayName, r.Role, r.PinHash.String, r.PinLength.Int16, r.PinUpdatedAt, r.PermissionsAdd, r.PermissionsRemove, r.DiscountLimitBp)
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.ID, Data: raw})
	}
	return items, nil
}

func encode(id uuid.UUID, name, role, hash string, pinLen int16, updated *time.Time, add, remove []string, limit int32) (json.RawMessage, error) {
	perms := auth.Effective(auth.Role(role), add, remove).Sorted()
	names := make([]string, len(perms))
	for i, p := range perms {
		names[i] = string(p)
	}
	return json.Marshal(api.DeviceStaff{
		ID: id, DisplayName: name, Role: auth.Role(role), PINHash: hash, PINLength: pinLen,
		PINUpdatedAt: updated, Permissions: names, DiscountLimitBP: limit,
	})
}
