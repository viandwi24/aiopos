package kitchen

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/kitchen/api"
	"pos/api/internal/modules/kitchen/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Service is the admin side of the module. It implements api.Service.
type Service struct {
	run      *tenant.Runner
	modules  platform.Modules
	business platform.Business
	now      func() time.Time
}

var _ api.Service = (*Service)(nil)

// NewService returns the admin service. now is time.Now in production; tests pass a fixed clock.
func NewService(run *tenant.Runner, modules platform.Modules, business platform.Business, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{run: run, modules: modules, business: business, now: now}
}

const maxCategories = 200

func (s *Service) active(ctx context.Context, tx pgx.Tx) error {
	on, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return err
	}
	if !on[api.Key] {
		return api.ErrNotActive.WithDetail("Nyalakan modul Layar dapur lebih dulu.")
	}
	return nil
}

func view(r store.ListStationsRow, cats map[uuid.UUID][]uuid.UUID) api.Station {
	c := cats[r.ID]
	if c == nil {
		c = []uuid.UUID{}
	}
	return api.Station{
		ID: r.ID, Name: r.Name, PrinterName: r.PrinterName.String, AutoPrint: r.AutoPrint,
		LateAfterMin: int(r.LateAfterMin), IsDefault: r.IsDefault, CategoryIDs: c,
	}
}

func list(ctx context.Context, q *store.Queries, businessID uuid.UUID) ([]api.Station, error) {
	rows, err := q.ListStations(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("kitchen stations: %w", err)
	}
	maps, err := q.StationCategories(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("kitchen station map: %w", err)
	}
	cats := map[uuid.UUID][]uuid.UUID{}
	for _, m := range maps {
		cats[m.StationID] = append(cats[m.StationID], m.CategoryID)
	}
	out := make([]api.Station, 0, len(rows))
	for _, r := range rows {
		out = append(out, view(r, cats))
	}
	return out, nil
}

// Stations implements api.Service.
func (s *Service) Stations(ctx context.Context, businessID uuid.UUID) ([]api.Station, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out []api.Station
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		var err error
		out, err = list(ctx, store.New(tx), businessID)
		return err
	})
	return out, err
}

func badRequest(format string, args ...any) error {
	return apperr.New(apperr.KindUnprocessable, "validation_failed", "Isian tidak valid").WithDetail(format, args...)
}

func checkName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := len([]rune(name)); n < 1 || n > 40 {
		return "", badRequest("Nama stasiun 1 sampai 40 huruf.")
	}
	return name, nil
}

func checkLate(n int) error {
	if n < 1 || n > 240 {
		return badRequest("Batas lama 1 sampai 240 menit.")
	}
	return nil
}

func checkPrinter(p string) (string, error) {
	p = strings.TrimSpace(p)
	if len([]rune(p)) > 60 {
		return "", badRequest("Nama printer paling panjang 60 huruf.")
	}
	return p, nil
}

func nameTaken(stations []api.Station, name string, except uuid.UUID) bool {
	for _, st := range stations {
		if st.ID != except && strings.EqualFold(st.Name, name) {
			return true
		}
	}
	return false
}

func setCategories(ctx context.Context, q *store.Queries, businessID, stationID uuid.UUID, ids []uuid.UUID) error {
	if len(ids) > maxCategories {
		return badRequest("Terlalu banyak kategori.")
	}
	uniq := map[uuid.UUID]bool{}
	var clean []uuid.UUID
	for _, id := range ids {
		if !uniq[id] {
			uniq[id] = true
			clean = append(clean, id)
		}
	}
	if len(clean) > 0 {
		n, err := q.CountCategories(ctx, store.CountCategoriesParams{BusinessID: businessID, Ids: clean})
		if err != nil {
			return err
		}
		if int(n) != len(clean) {
			return api.ErrUnknownCategory.WithDetail("Ada kategori yang tidak ada di usaha ini.")
		}
	}
	if err := q.ClearStationCategories(ctx, store.ClearStationCategoriesParams{BusinessID: businessID, StationID: stationID}); err != nil {
		return err
	}
	for _, id := range clean {
		if err := q.MapCategory(ctx, store.MapCategoryParams{BusinessID: businessID, StationID: stationID, CategoryID: id}); err != nil {
			return err
		}
	}
	return nil
}

func find(stations []api.Station, id uuid.UUID) (api.Station, bool) {
	for _, st := range stations {
		if st.ID == id {
			return st, true
		}
	}
	return api.Station{}, false
}

// CreateStation implements api.Service.
func (s *Service) CreateStation(ctx context.Context, businessID uuid.UUID, in api.StationInput) (api.Station, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Station
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		if in.ID == uuid.Nil || in.Name == nil {
			return badRequest("id dan name wajib.")
		}
		name, err := checkName(*in.Name)
		if err != nil {
			return err
		}
		late := DefaultLateAfterMin
		if in.LateAfterMin != nil {
			late = *in.LateAfterMin
		}
		if err := checkLate(late); err != nil {
			return err
		}
		printer := ""
		if in.PrinterName != nil {
			if printer, err = checkPrinter(*in.PrinterName); err != nil {
				return err
			}
		}
		q := store.New(tx)
		if _, err := q.LockStations(ctx, businessID); err != nil {
			return err
		}
		if _, err := q.GetStation(ctx, store.GetStationParams{BusinessID: businessID, ID: in.ID}); err == nil {
			return api.ErrStationIDTaken.WithDetail("Stasiun %s sudah ada.", in.ID)
		} else if err != pgx.ErrNoRows {
			return err
		}
		stations, err := list(ctx, q, businessID)
		if err != nil {
			return err
		}
		if nameTaken(stations, name, uuid.Nil) {
			return api.ErrStationNameUsed.WithDetail("Sudah ada stasiun bernama %s.", name)
		}
		if err := q.InsertStation(ctx, store.InsertStationParams{
			ID: in.ID, BusinessID: businessID, Name: name, PrinterName: text(printer),
			AutoPrint: in.AutoPrint != nil && *in.AutoPrint, LateAfterMin: int32(late), IsDefault: len(stations) == 0,
		}); err != nil {
			return fmt.Errorf("kitchen insert station: %w", err)
		}
		if in.CategoryIDs != nil {
			if err := setCategories(ctx, q, businessID, in.ID, *in.CategoryIDs); err != nil {
				return err
			}
		}
		stations, err = list(ctx, q, businessID)
		if err != nil {
			return err
		}
		out, _ = find(stations, in.ID)
		return nil
	})
	return out, err
}

// UpdateStation implements api.Service.
func (s *Service) UpdateStation(ctx context.Context, businessID, id uuid.UUID, in api.StationInput) (api.Station, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Station
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		if _, err := q.LockStations(ctx, businessID); err != nil {
			return err
		}
		stations, err := list(ctx, q, businessID)
		if err != nil {
			return err
		}
		cur, ok := find(stations, id)
		if !ok {
			return api.ErrStationNotFound.WithDetail("Stasiun %s tidak ada.", id)
		}
		name, printer, auto, late := cur.Name, cur.PrinterName, cur.AutoPrint, cur.LateAfterMin
		if in.Name != nil {
			if name, err = checkName(*in.Name); err != nil {
				return err
			}
			if nameTaken(stations, name, id) {
				return api.ErrStationNameUsed.WithDetail("Sudah ada stasiun bernama %s.", name)
			}
		}
		if in.PrinterName != nil {
			if printer, err = checkPrinter(*in.PrinterName); err != nil {
				return err
			}
		}
		if in.AutoPrint != nil {
			auto = *in.AutoPrint
		}
		if in.LateAfterMin != nil {
			late = *in.LateAfterMin
			if err := checkLate(late); err != nil {
				return err
			}
		}
		if err := q.UpdateStation(ctx, store.UpdateStationParams{
			BusinessID: businessID, ID: id, Name: name, PrinterName: text(printer), AutoPrint: auto, LateAfterMin: int32(late),
		}); err != nil {
			return err
		}
		if in.CategoryIDs != nil {
			if err := setCategories(ctx, q, businessID, id, *in.CategoryIDs); err != nil {
				return err
			}
		}
		if in.Archived != nil && *in.Archived {
			if err := archive(ctx, q, businessID, cur, stations); err != nil {
				return err
			}
		}
		stations, err = list(ctx, q, businessID)
		if err != nil {
			return err
		}
		if in.Archived != nil && *in.Archived {
			out = api.Station{ID: id, Name: name, PrinterName: printer, AutoPrint: auto, LateAfterMin: late, CategoryIDs: []uuid.UUID{}}
			return nil
		}
		out, _ = find(stations, id)
		return nil
	})
	return out, err
}

// archive retires a station. Its categories go back to the default station by losing their row; if
// it was the default, the next station takes over, so a business with a station always has one.
func archive(ctx context.Context, q *store.Queries, businessID uuid.UUID, cur api.Station, stations []api.Station) error {
	var next *api.Station
	for i := range stations {
		if stations[i].ID != cur.ID {
			next = &stations[i]
			break
		}
	}
	if next == nil {
		return api.ErrLastStation.WithDetail("Biarkan satu stasiun aktif, atau ubah namanya.")
	}
	if err := q.ClearStationCategories(ctx, store.ClearStationCategoriesParams{BusinessID: businessID, StationID: cur.ID}); err != nil {
		return err
	}
	if err := q.ArchiveStation(ctx, store.ArchiveStationParams{BusinessID: businessID, ID: cur.ID}); err != nil {
		return err
	}
	if cur.IsDefault {
		return q.MakeDefaultStation(ctx, store.MakeDefaultStationParams{BusinessID: businessID, ID: next.ID})
	}
	return nil
}

// Summary implements api.Service.
func (s *Service) Summary(ctx context.Context, businessID uuid.UUID, date string, outlets []uuid.UUID) (api.Summary, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Summary
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		tz, err := s.business.Timezone(ctx, tx)
		if err != nil {
			return err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return fmt.Errorf("business time zone %q: %w", tz, err)
		}
		if date == "" {
			date = s.now().In(loc).Format("2006-01-02")
		}
		day, err := time.ParseInLocation("2006-01-02", date, loc)
		if err != nil {
			return apperr.ErrBadRequest.WithDetail("Tanggal harus berbentuk YYYY-MM-DD.")
		}
		row, err := store.New(tx).Summary(ctx, store.SummaryParams{
			BusinessID: businessID, FromTs: day, ToTs: day.AddDate(0, 0, 1), OutletIds: outlets,
		})
		if err != nil {
			return fmt.Errorf("kitchen summary: %w", err)
		}
		out = api.Summary{Date: date, Timezone: tz, Tickets: row.Tickets, Waiting: row.Waiting, AvgWaitSec: row.AvgWaitS, MaxWaitSec: row.MaxWaitS}
		return nil
	})
	return out, err
}
