package attendance

// Outlet coordinates for the radius check, and the bulk schedule. Both are plain configuration (no transaction
// facts): coordinates and shifts may be replaced and cleared. The tablet, not the server, measures the distance
// (docs/specs/modules/staff-attendance.md, "Lokasi").

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/attendance/api"
	"pos/api/internal/modules/attendance/store"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

func f8(v pgtype.Float8) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

// Locations implements api.Service.
func (s *Service) Locations(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID) ([]api.OutletLocation, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out []api.OutletLocation
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		rows, err := store.New(tx).ListLocations(ctx, store.ListLocationsParams{BusinessID: businessID, AllOutlets: outlets == nil, Outlets: nonNil(outlets)})
		if err != nil {
			return fmt.Errorf("attendance locations: %w", err)
		}
		out = make([]api.OutletLocation, 0, len(rows))
		for _, r := range rows {
			out = append(out, api.OutletLocation{OutletID: r.ID, Name: r.Name, Latitude: f8(r.Latitude), Longitude: f8(r.Longitude)})
		}
		return nil
	})
	return out, err
}

// SetLocation implements api.Service. Both coordinates or neither: neither clears them (the location is then not checked).
func (s *Service) SetLocation(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, outletID uuid.UUID, lat, lng *float64) (api.OutletLocation, error) {
	if (lat == nil) != (lng == nil) {
		return api.OutletLocation{}, badRequest("Isi lintang dan bujur sekaligus, atau kosongkan keduanya.")
	}
	if lat != nil {
		if math.IsNaN(*lat) || math.IsNaN(*lng) || *lat < -90 || *lat > 90 || *lng < -180 || *lng > 180 {
			return api.OutletLocation{}, badRequest("Lintang -90 sampai 90 dan bujur -180 sampai 180.")
		}
	}
	if err := scope.Check(outletID); err != nil {
		return api.OutletLocation{}, err
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.OutletLocation
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		ok, err := q.OutletActive(ctx, store.OutletActiveParams{BusinessID: businessID, ID: outletID})
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrUnknownOutlet.WithDetail("Outlet %s tidak dikenal.", outletID)
		}
		if lat == nil {
			err = q.DeleteLocation(ctx, store.DeleteLocationParams{BusinessID: businessID, OutletID: outletID})
		} else {
			err = q.UpsertLocation(ctx, store.UpsertLocationParams{BusinessID: businessID, OutletID: outletID, Latitude: *lat, Longitude: *lng})
		}
		if err != nil {
			return fmt.Errorf("attendance set location: %w", err)
		}
		rows, err := q.ListLocations(ctx, store.ListLocationsParams{BusinessID: businessID, AllOutlets: false, Outlets: []uuid.UUID{outletID}})
		if err != nil {
			return err
		}
		if len(rows) == 1 {
			out = api.OutletLocation{OutletID: rows[0].ID, Name: rows[0].Name, Latitude: f8(rows[0].Latitude), Longitude: f8(rows[0].Longitude)}
		}
		return nil
	})
	return out, err
}

// BulkSchedule implements api.Service. The same pattern again changes nothing: shifts are keyed by staff and
// day and written with the same id, so a repeat counts every day as unchanged.
func (s *Service) BulkSchedule(ctx context.Context, businessID uuid.UUID, in api.BulkSchedule, outlets []uuid.UUID) (api.BulkResult, error) {
	var res api.BulkResult
	a, err := parseDate(in.From)
	if err != nil {
		return res, err
	}
	b, err := parseDate(in.To)
	if err != nil {
		return res, err
	}
	if b.Before(a) {
		return res, badRequest("Tanggal akhir sebelum tanggal awal.")
	}
	if int(b.Sub(a)/(24*time.Hour))+1 > api.MaxBulkDays {
		return res, badRequest("Jadwal massal paling lama %d hari.", api.MaxBulkDays)
	}
	if !hhmm.MatchString(in.Start) || !hhmm.MatchString(in.End) || in.Start == in.End {
		return res, badRequest("Jam kerja %s-%s tidak valid: pakai HH:MM dan jam mulai berbeda dari jam selesai.", in.Start, in.End)
	}
	if len(in.StaffIDs) == 0 || len(in.StaffIDs) > api.MaxBulkStaff {
		return res, badRequest("Pilih 1 sampai %d staf.", api.MaxBulkStaff)
	}
	days := map[time.Weekday]bool{}
	for _, d := range in.Weekdays {
		if d < 1 || d > 7 {
			return res, badRequest("Hari dalam seminggu 1 (Senin) sampai 7 (Minggu).")
		}
		days[time.Weekday(d%7)] = true
	}
	if len(days) == 0 {
		return res, badRequest("Pilih sedikitnya satu hari dalam seminggu.")
	}
	staff := map[uuid.UUID]bool{}
	for _, id := range in.StaffIDs {
		staff[id] = true
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		loc, _, err := s.begin(ctx, tx)
		if err != nil {
			return err
		}
		q := store.New(tx)
		today, _ := parseDate(s.now().In(loc).Format(dateLayout))
		if a.Before(today) {
			return api.ErrScheduleInPast.WithDetail("Jadwal massal dimulai dari hari ini; hari yang sudah lewat tidak bisa diubah.")
		}
		visible, err := staffOf(ctx, q, businessID, outlets, localStart(a, loc), localStart(b.AddDate(0, 0, 1), loc))
		if err != nil {
			return err
		}
		ok := map[uuid.UUID]bool{}
		for _, p := range visible {
			ok[p.ID] = true
		}
		ids := make([]uuid.UUID, 0, len(staff))
		for id := range staff {
			if !ok[id] {
				return api.ErrUnknownStaff.WithDetail("Staf %s tidak dikenal.", id)
			}
			ids = append(ids, id)
		}
		cur, err := q.ListScheduleKeys(ctx, store.ListScheduleKeysParams{BusinessID: businessID, FromDate: a, ToDate: b, MembershipIds: ids})
		if err != nil {
			return fmt.Errorf("attendance bulk read: %w", err)
		}
		have := map[string]string{}
		for _, r := range cur {
			have[r.MembershipID.String()+r.WorkDate.Format(dateLayout)] = r.StartTime + "-" + r.EndTime
		}
		for _, id := range ids {
			for d := a; !d.After(b); d = d.AddDate(0, 0, 1) {
				if !days[d.Weekday()] {
					continue
				}
				date := d.Format(dateLayout)
				switch had, found := have[id.String()+date]; {
				case found && had == in.Start+"-"+in.End:
					res.Unchanged++
					continue
				case found:
					res.Updated++
				default:
					res.Created++
				}
				if err := q.UpsertSchedule(ctx, store.UpsertScheduleParams{
					ID: scheduleID(businessID, id, date), BusinessID: businessID, MembershipID: id, WorkDate: d, StartTime: in.Start, EndTime: in.End,
				}); err != nil {
					return fmt.Errorf("attendance bulk schedule: %w", err)
				}
			}
		}
		return nil
	})
	return res, err
}
