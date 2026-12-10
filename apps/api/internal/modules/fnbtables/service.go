package fnbtables

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/fnbtables/api"
	"pos/api/internal/modules/fnbtables/store"
	"pos/api/internal/platform/tenant"
)

// Service manages areas and tables for the admin. It implements api.Service.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
}

var _ api.Service = (*Service)(nil)

// NewService returns the service.
func NewService(run *tenant.Runner, modules platform.Modules) *Service {
	return &Service{run: run, modules: modules}
}

func (s *Service) active(ctx context.Context, tx pgx.Tx) error {
	keys, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return err
	}
	if !keys[api.Key] {
		return api.ErrNotActive.WithDetail("Nyalakan modul Meja lebih dulu.")
	}
	return nil
}

func cleanName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > api.MaxNameLen {
		return "", api.ErrInvalid.WithDetail("Nama wajib dan paling panjang %d karakter.", api.MaxNameLen)
	}
	return n, nil
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func intPtr(v pgtype.Int4) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int32)
	return &n
}

func uuidPtr(n uuid.NullUUID) *uuid.UUID {
	if !n.Valid {
		return nil
	}
	return &n.UUID
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func parseBills(raw []byte) ([]api.Bill, error) {
	var in []struct {
		OrderID uuid.UUID `json:"order_id"`
		Role    string    `json:"role"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("table bills: %w", err)
	}
	out := make([]api.Bill, 0, len(in))
	for _, b := range in {
		out = append(out, api.Bill{OrderID: b.OrderID, Role: b.Role})
	}
	return out, nil
}

func toTable(id, outlet uuid.UUID, area uuid.NullUUID, areaName pgtype.Text, name string, seats pgtype.Int4, sort int32, archived *time.Time, bills []byte) (api.Table, error) {
	b, err := parseBills(bills)
	if err != nil {
		return api.Table{}, err
	}
	return api.Table{
		ID: id, OutletID: outlet, AreaID: uuidPtr(area), AreaName: textPtr(areaName), Name: name,
		Seats: intPtr(seats), Sort: int(sort), ArchivedAt: archived, Bills: b,
	}, nil
}

// Floor implements api.Service.
func (s *Service) Floor(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID) ([]api.Area, []api.Table, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var (
		areas  []api.Area
		tables []api.Table
	)
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		scopes := []uuid.NullUUID{{}} // nil: one query for every outlet
		if outlets != nil {
			scopes = scopes[:0]
			for _, o := range outlets {
				scopes = append(scopes, nullUUID(o))
			}
		}
		for _, o := range scopes {
			as, err := q.ListAreas(ctx, store.ListAreasParams{BusinessID: businessID, OutletID: o})
			if err != nil {
				return err
			}
			for _, a := range as {
				areas = append(areas, api.Area{ID: a.ID, OutletID: a.OutletID, Name: a.Name, Sort: int(a.Sort), CreatedAt: a.CreatedAt})
			}
			ts, err := q.ListTables(ctx, store.ListTablesParams{BusinessID: businessID, OutletID: o, IncludeArchived: false})
			if err != nil {
				return err
			}
			for _, r := range ts {
				t, err := toTable(r.ID, r.OutletID, r.AreaID, r.AreaName, r.Name, r.Seats, r.Sort, r.ArchivedAt, r.Bills)
				if err != nil {
					return err
				}
				tables = append(tables, t)
			}
		}
		return nil
	})
	return areas, tables, err
}
