package fnbtables

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/fnbtables/api"
	"pos/api/internal/modules/fnbtables/store"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// CreateArea implements api.Service.
func (s *Service) CreateArea(ctx context.Context, businessID uuid.UUID, a api.Area) (api.Area, error) {
	name, err := cleanName(a.Name)
	if err != nil {
		return api.Area{}, err
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Area
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		n, err := q.InsertArea(ctx, store.InsertAreaParams{ID: a.ID, BusinessID: businessID, OutletID: a.OutletID, Name: name, Sort: int32(a.Sort)})
		if isUnique(err) {
			return api.ErrNameTaken.WithDetail("Area %q sudah ada di outlet ini.", name)
		}
		if err != nil {
			return err
		}
		row, err := q.GetArea(ctx, store.GetAreaParams{BusinessID: businessID, ID: a.ID})
		if err != nil || row.OutletID != a.OutletID {
			return api.ErrInvalid.WithDetail("ID area sudah dipakai.")
		}
		_ = n // a resend of the same id and name answers with the stored area
		out = api.Area{ID: row.ID, OutletID: row.OutletID, Name: row.Name, Sort: int(row.Sort)}
		return nil
	})
	return out, err
}

// UpdateArea implements api.Service.
func (s *Service) UpdateArea(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, id uuid.UUID, name *string, sort *int) (api.Area, error) {
	var nm pgtype.Text
	if name != nil {
		n, err := cleanName(*name)
		if err != nil {
			return api.Area{}, err
		}
		nm = text(n)
	}
	var so pgtype.Int4
	if sort != nil {
		so = pgtype.Int4{Int32: int32(*sort), Valid: true}
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Area
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		if err := s.areaScope(ctx, q, businessID, scope, id); err != nil {
			return err
		}
		n, err := q.UpdateArea(ctx, store.UpdateAreaParams{BusinessID: businessID, ID: id, Name: nm, Sort: so})
		if isUnique(err) {
			return api.ErrNameTaken.WithDetail("Nama area sudah dipakai di outlet ini.")
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return api.ErrUnknownArea
		}
		row, err := q.GetArea(ctx, store.GetAreaParams{BusinessID: businessID, ID: id})
		if err != nil {
			return err
		}
		out = api.Area{ID: row.ID, OutletID: row.OutletID, Name: row.Name, Sort: int(row.Sort)}
		return touchAreaTables(ctx, tx, businessID, row.OutletID, id)
	})
	return out, err
}

// touchAreaTables re-announces the tables of an area (their area name is part of what devices pull).
func touchAreaTables(ctx context.Context, tx pgx.Tx, businessID, outlet, area uuid.UUID) error {
	rows, err := store.New(tx).ListTables(ctx, store.ListTablesParams{BusinessID: businessID, OutletID: nullUUID(outlet)})
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for _, r := range rows {
		if r.AreaID.Valid && r.AreaID.UUID == area {
			ids = append(ids, r.ID)
		}
	}
	return touch(ctx, tx, businessID, uuid.NullUUID{}, uuid.NullUUID{}, ids...)
}

// ArchiveArea implements api.Service.
func (s *Service) ArchiveArea(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, id uuid.UUID) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	return s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		if err := s.areaScope(ctx, q, businessID, scope, id); err != nil {
			return err
		}
		n, err := q.ArchiveArea(ctx, store.ArchiveAreaParams{BusinessID: businessID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return api.ErrUnknownArea
		}
		moved, err := q.DetachAreaTables(ctx, store.DetachAreaTablesParams{BusinessID: businessID, AreaID: nullUUID(id)})
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(moved))
		for _, m := range moved {
			ids = append(ids, m.ID)
		}
		return touch(ctx, tx, businessID, uuid.NullUUID{}, uuid.NullUUID{}, ids...)
	})
}

func (s *Service) areaOK(ctx context.Context, q *store.Queries, businessID, outlet uuid.UUID, area *uuid.UUID) error {
	if area == nil {
		return nil
	}
	a, err := q.GetArea(ctx, store.GetAreaParams{BusinessID: businessID, ID: *area})
	if err != nil || a.ArchivedAt != nil || a.OutletID != outlet {
		return api.ErrUnknownArea.WithDetail("Area %s tidak ada di outlet ini.", *area)
	}
	return nil
}

// CreateTables implements api.Service.
func (s *Service) CreateTables(ctx context.Context, businessID, outletID uuid.UUID, items []api.NewTable) ([]api.Table, error) {
	if len(items) == 0 || len(items) > api.MaxCreateBatch {
		return nil, api.ErrInvalid.WithDetail("Kirim 1 sampai %d meja sekaligus.", api.MaxCreateBatch)
	}
	names := make([]string, len(items))
	for i, it := range items {
		n, err := cleanName(it.Name)
		if err != nil {
			return nil, err
		}
		if it.Seats != nil && (*it.Seats < 1 || *it.Seats > 99) {
			return nil, api.ErrInvalid.WithDetail("Jumlah kursi 1 sampai 99.")
		}
		names[i] = n
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out []api.Table
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		have, err := q.CountActiveTables(ctx, store.CountActiveTablesParams{BusinessID: businessID, OutletID: outletID})
		if err != nil {
			return err
		}
		if int(have)+len(items) > api.MaxTablesPerOutlet {
			return api.ErrTooMany.WithDetail("Satu outlet paling banyak %d meja.", api.MaxTablesPerOutlet)
		}
		var ids []uuid.UUID
		for i, it := range items {
			if err := s.areaOK(ctx, q, businessID, outletID, it.AreaID); err != nil {
				return err
			}
			seats := pgtype.Int4{}
			if it.Seats != nil {
				seats = pgtype.Int4{Int32: int32(*it.Seats), Valid: true}
			}
			area := uuid.NullUUID{}
			if it.AreaID != nil {
				area = nullUUID(*it.AreaID)
			}
			n, err := q.InsertTable(ctx, store.InsertTableParams{
				ID: it.ID, BusinessID: businessID, OutletID: outletID, AreaID: area, Name: names[i], Seats: seats, Sort: int32(have) + int32(i),
			})
			if isUnique(err) {
				return api.ErrNameTaken.WithDetail("Meja %q sudah ada di outlet ini.", names[i])
			}
			if err != nil {
				return err
			}
			if n == 1 {
				ids = append(ids, it.ID)
			}
		}
		if err := touch(ctx, tx, businessID, uuid.NullUUID{}, uuid.NullUUID{}, ids...); err != nil {
			return err
		}
		rows, err := q.ListTables(ctx, store.ListTablesParams{BusinessID: businessID, OutletID: nullUUID(outletID)})
		if err != nil {
			return err
		}
		want := map[uuid.UUID]bool{}
		for _, it := range items {
			want[it.ID] = true
		}
		for _, r := range rows {
			if !want[r.ID] {
				continue
			}
			t, err := toTable(r.ID, r.OutletID, r.AreaID, r.AreaName, r.Name, r.Seats, r.Sort, r.ArchivedAt, r.Bills)
			if err != nil {
				return err
			}
			out = append(out, t)
		}
		return nil
	})
	return out, err
}

// UpdateTable implements api.Service.
func (s *Service) UpdateTable(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, id uuid.UUID, p api.TablePatch) (api.Table, error) {
	var name pgtype.Text
	if p.Name != nil {
		n, err := cleanName(*p.Name)
		if err != nil {
			return api.Table{}, err
		}
		name = text(n)
	}
	if p.Seats != nil && (*p.Seats < 1 || *p.Seats > 99) {
		return api.Table{}, api.ErrInvalid.WithDetail("Jumlah kursi 1 sampai 99.")
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Table
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		cur, err := q.GetTable(ctx, store.GetTableParams{BusinessID: businessID, ID: id})
		if err != nil || cur.ArchivedAt != nil {
			return api.ErrUnknownTable
		}
		if err := scope.Check(cur.OutletID); err != nil {
			return err
		}
		if p.SetArea {
			if err := s.areaOK(ctx, q, businessID, cur.OutletID, p.AreaID); err != nil {
				return err
			}
		}
		up := store.UpdateTableParams{BusinessID: businessID, ID: id, Name: name, SetSeats: p.SetSeats, SetArea: p.SetArea}
		if p.Sort != nil {
			up.Sort = pgtype.Int4{Int32: int32(*p.Sort), Valid: true}
		}
		if p.Seats != nil {
			up.Seats = pgtype.Int4{Int32: int32(*p.Seats), Valid: true}
		}
		if p.AreaID != nil {
			up.AreaID = nullUUID(*p.AreaID)
		}
		if _, err := q.UpdateTable(ctx, up); isUnique(err) {
			return api.ErrNameTaken.WithDetail("Nama meja sudah dipakai di outlet ini.")
		} else if err != nil {
			return err
		}
		if err := touch(ctx, tx, businessID, uuid.NullUUID{}, uuid.NullUUID{}, id); err != nil {
			return err
		}
		rows, err := q.ListTables(ctx, store.ListTablesParams{BusinessID: businessID, OutletID: nullUUID(cur.OutletID)})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.ID == id {
				out, err = toTable(r.ID, r.OutletID, r.AreaID, r.AreaName, r.Name, r.Seats, r.Sort, r.ArchivedAt, r.Bills)
				return err
			}
		}
		return api.ErrUnknownTable
	})
	return out, err
}

// ArchiveTable implements api.Service.
func (s *Service) ArchiveTable(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, id uuid.UUID) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	return s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		cur, err := q.GetTable(ctx, store.GetTableParams{BusinessID: businessID, ID: id})
		if err != nil || cur.ArchivedAt != nil {
			return api.ErrUnknownTable
		}
		if err := scope.Check(cur.OutletID); err != nil {
			return err
		}
		n, err := q.CountLiveBillsOfTable(ctx, store.CountLiveBillsOfTableParams{BusinessID: businessID, TableID: id})
		if err != nil {
			return err
		}
		if n > 0 {
			return api.ErrTableInUse.WithDetail("Meja masih punya tagihan terbuka.")
		}
		if _, err := q.ArchiveTable(ctx, store.ArchiveTableParams{BusinessID: businessID, ID: id}); err != nil {
			return err
		}
		return touch(ctx, tx, businessID, uuid.NullUUID{}, uuid.NullUUID{}, id)
	})
}

func (s *Service) areaScope(ctx context.Context, q *store.Queries, businessID uuid.UUID, scope auth.OutletScope, id uuid.UUID) error {
	a, err := q.GetArea(ctx, store.GetAreaParams{BusinessID: businessID, ID: id})
	if err != nil || a.ArchivedAt != nil {
		return api.ErrUnknownArea
	}
	return scope.Check(a.OutletID)
}
