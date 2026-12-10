package attendance

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/attendance/api"
	"pos/api/internal/modules/attendance/store"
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

func badRequest(format string, args ...any) error {
	return apperr.New(apperr.KindUnprocessable, "validation_failed", "Isian tidak valid").WithDetail(format, args...)
}

func (s *Service) active(ctx context.Context, tx pgx.Tx) error {
	on, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return err
	}
	if !on[api.Key] {
		return api.ErrNotActive.WithDetail("Nyalakan modul Absensi dan jadwal lebih dulu.")
	}
	return nil
}

// begin does what every method starts with: the module is on, and the business's time zone is known.
func (s *Service) begin(ctx context.Context, tx pgx.Tx) (*time.Location, string, error) {
	if err := s.active(ctx, tx); err != nil {
		return nil, "", err
	}
	name, err := s.business.Timezone(ctx, tx)
	if err != nil {
		return nil, "", err
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, "", fmt.Errorf("attendance time zone %q: %w", name, err)
	}
	return loc, name, nil
}

func loadSettings(ctx context.Context, q *store.Queries, businessID uuid.UUID) (api.Settings, error) {
	r, err := q.GetSettings(ctx, businessID)
	if err != nil {
		if isNoRows(err) {
			return api.DefaultSettings, nil
		}
		return api.Settings{}, fmt.Errorf("attendance settings: %w", err)
	}
	return api.Settings{LateToleranceMin: int(r.LateToleranceMin), EarlyToleranceMin: int(r.EarlyToleranceMin), BreaksEnabled: r.BreaksEnabled, MaxOfflineHours: int(r.MaxOfflineHours), RadiusM: int(r.AttendanceRadiusM)}, nil
}

// Settings implements api.Service.
func (s *Service) Settings(ctx context.Context, businessID uuid.UUID) (api.Settings, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Settings
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		var err error
		out, err = loadSettings(ctx, store.New(tx), businessID)
		return err
	})
	return out, err
}

// UpdateSettings implements api.Service.
func (s *Service) UpdateSettings(ctx context.Context, businessID uuid.UUID, in api.SettingsPatch) (api.Settings, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Settings
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		cur, err := loadSettings(ctx, q, businessID)
		if err != nil {
			return err
		}
		if in.LateToleranceMin != nil {
			cur.LateToleranceMin = *in.LateToleranceMin
		}
		if in.EarlyToleranceMin != nil {
			cur.EarlyToleranceMin = *in.EarlyToleranceMin
		}
		if in.BreaksEnabled != nil {
			cur.BreaksEnabled = *in.BreaksEnabled
		}
		if in.MaxOfflineHours != nil {
			cur.MaxOfflineHours = *in.MaxOfflineHours
		}
		if in.RadiusM != nil {
			cur.RadiusM = *in.RadiusM
		}
		if cur.RadiusM < api.RadiusMinM || cur.RadiusM > api.RadiusMaxM {
			return badRequest("Radius lokasi %d sampai %d meter.", api.RadiusMinM, api.RadiusMaxM)
		}
		if cur.MaxOfflineHours < 1 || cur.MaxOfflineHours > api.MaxOfflineHoursLimit {
			return badRequest("Batas offline 1 sampai %d jam.", api.MaxOfflineHoursLimit)
		}
		for _, v := range []int{cur.LateToleranceMin, cur.EarlyToleranceMin} {
			if v < 0 || v > api.MaxToleranceMin {
				return badRequest("Toleransi 0 sampai %d menit.", api.MaxToleranceMin)
			}
		}
		out = cur
		return q.UpsertSettings(ctx, store.UpsertSettingsParams{
			BusinessID: businessID, LateToleranceMin: int32(cur.LateToleranceMin),
			EarlyToleranceMin: int32(cur.EarlyToleranceMin), BreaksEnabled: cur.BreaksEnabled, MaxOfflineHours: int32(cur.MaxOfflineHours), AttendanceRadiusM: int32(cur.RadiusM),
		})
	})
	return out, err
}

var hhmm = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func parseDate(s string) (time.Time, error) {
	d, err := time.Parse(dateLayout, s)
	if err != nil {
		return time.Time{}, badRequest("Tanggal %q harus berbentuk YYYY-MM-DD.", s)
	}
	return d, nil
}

func checkMonday(s string) (time.Time, error) {
	d, err := parseDate(s)
	if err != nil {
		return d, err
	}
	if d.Weekday() != time.Monday {
		return d, api.ErrWeekNotMonday.WithDetail("%s bukan hari Senin.", s)
	}
	return d, nil
}

// localStart is local midnight of a date.
func localStart(d time.Time, loc *time.Location) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
}

// staffOf lists the staff the caller may see whose rows are in the window.
func staffOf(ctx context.Context, q *store.Queries, businessID uuid.UUID, outlets []uuid.UUID, from, to time.Time) ([]api.Staff, error) {
	rows, err := q.ListStaff(ctx, store.ListStaffParams{
		BusinessID: businessID, FromAt: from, ToAt: to, AllOutlets: outlets == nil, Outlets: nonNil(outlets),
	})
	if err != nil {
		return nil, fmt.Errorf("attendance staff: %w", err)
	}
	out := make([]api.Staff, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.Staff{ID: r.ID, Name: r.DisplayName, Role: r.Role})
	}
	return out, nil
}

func nonNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

func staffIDs(st []api.Staff) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(st))
	for _, p := range st {
		ids = append(ids, p.ID)
	}
	return ids
}

func weekOf(ctx context.Context, q *store.Queries, businessID uuid.UUID, weekStart time.Time, loc *time.Location, outlets []uuid.UUID) (api.Week, error) {
	st, err := staffOf(ctx, q, businessID, outlets, localStart(weekStart, loc), localStart(weekStart.AddDate(0, 0, 7), loc))
	if err != nil {
		return api.Week{}, err
	}
	rows, err := q.ListSchedules(ctx, store.ListSchedulesParams{BusinessID: businessID, FromDate: weekStart, ToDate: weekStart.AddDate(0, 0, 6)})
	if err != nil {
		return api.Week{}, fmt.Errorf("attendance schedules: %w", err)
	}
	visible := map[uuid.UUID]bool{}
	for _, p := range st {
		visible[p.ID] = true
	}
	w := api.Week{WeekStart: weekStart.Format(dateLayout), Staff: st, Entries: []api.ScheduleEntry{}}
	for _, r := range rows {
		if visible[r.MembershipID] {
			w.Entries = append(w.Entries, api.ScheduleEntry{
				MembershipID: r.MembershipID, Date: r.WorkDate.Format(dateLayout), Shift: api.Shift{Start: r.StartTime, End: r.EndTime},
			})
		}
	}
	return w, nil
}

// Week implements api.Service.
func (s *Service) Week(ctx context.Context, businessID uuid.UUID, weekStart string, outlets []uuid.UUID) (api.Week, error) {
	start, err := checkMonday(weekStart)
	if err != nil {
		return api.Week{}, err
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Week
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		loc, _, err := s.begin(ctx, tx)
		if err != nil {
			return err
		}
		out, err = weekOf(ctx, store.New(tx), businessID, start, loc, outlets)
		return err
	})
	return out, err
}

func scheduleID(businessID, membership uuid.UUID, date string) uuid.UUID {
	return uuid.NewSHA1(businessID, []byte("staff_attendance_schedule:"+membership.String()+":"+date))
}

// SetWeek implements api.Service.
func (s *Service) SetWeek(ctx context.Context, businessID uuid.UUID, weekStart string, entries []api.ScheduleEntry, outlets []uuid.UUID) (api.Week, error) {
	start, err := checkMonday(weekStart)
	if err != nil {
		return api.Week{}, err
	}
	if len(entries) > 7*500 {
		return api.Week{}, badRequest("Terlalu banyak jadwal dalam satu minggu.")
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Week
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		loc, _, err := s.begin(ctx, tx)
		if err != nil {
			return err
		}
		q := store.New(tx)
		cur, err := weekOf(ctx, q, businessID, start, loc, outlets)
		if err != nil {
			return err
		}
		visible := map[uuid.UUID]bool{}
		for _, p := range cur.Staff {
			visible[p.ID] = true
		}
		today, _ := parseDate(s.now().In(loc).Format(dateLayout))
		past, err := pastGuard(ctx, q, businessID, start, today, cur.Staff)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, e := range entries {
			d, err := parseDate(e.Date)
			if err != nil {
				return err
			}
			if d.Before(start) || d.After(start.AddDate(0, 0, 6)) {
				return badRequest("Tanggal %s di luar minggu %s.", e.Date, weekStart)
			}
			if !hhmm.MatchString(e.Start) || !hhmm.MatchString(e.End) || e.Start == e.End {
				return badRequest("Jam kerja %s-%s tidak valid: pakai HH:MM dan jam mulai berbeda dari jam selesai.", e.Start, e.End)
			}
			if !visible[e.MembershipID] {
				return api.ErrUnknownStaff.WithDetail("Staf %s tidak dikenal.", e.MembershipID)
			}
			key := e.MembershipID.String() + e.Date
			if seen[key] {
				return badRequest("Satu staf hanya boleh punya satu jadwal per hari (%s).", e.Date)
			}
			seen[key] = true
			if d.Before(today) && past[key] != e.Start+"-"+e.End {
				return api.ErrScheduleInPast.WithDetail("Jadwal %s sudah lewat; koreksi lewat catatan absensi.", e.Date)
			}
		}
		for key := range past {
			if !seen[key] {
				return api.ErrScheduleInPast.WithDetail("Jadwal hari yang sudah lewat tidak boleh dihapus.")
			}
		}
		if err := q.DeleteSchedules(ctx, store.DeleteSchedulesParams{
			BusinessID: businessID, FromDate: maxDate(start, today), ToDate: start.AddDate(0, 0, 6), MembershipIds: staffIDs(cur.Staff),
		}); err != nil {
			return fmt.Errorf("attendance clear week: %w", err)
		}
		for _, e := range entries {
			d, _ := parseDate(e.Date)
			if d.Before(today) {
				continue // unchanged, checked above
			}
			if err := q.UpsertSchedule(ctx, store.UpsertScheduleParams{
				ID: scheduleID(businessID, e.MembershipID, e.Date), BusinessID: businessID, MembershipID: e.MembershipID,
				WorkDate: d, StartTime: e.Start, EndTime: e.End,
			}); err != nil {
				return fmt.Errorf("attendance schedule: %w", err)
			}
		}
		out, err = weekOf(ctx, q, businessID, start, loc, outlets)
		return err
	})
	return out, err
}

// CopyWeek implements api.Service.
func (s *Service) CopyWeek(ctx context.Context, businessID uuid.UUID, from, to string, overwrite bool, outlets []uuid.UUID) (api.Week, error) {
	a, err := checkMonday(from)
	if err != nil {
		return api.Week{}, err
	}
	b, err := checkMonday(to)
	if err != nil {
		return api.Week{}, err
	}
	if a.Equal(b) {
		return api.Week{}, badRequest("Minggu asal dan tujuan harus berbeda.")
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Week
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		loc, _, err := s.begin(ctx, tx)
		if err != nil {
			return err
		}
		q := store.New(tx)
		src, err := weekOf(ctx, q, businessID, a, loc, outlets)
		if err != nil {
			return err
		}
		dst, err := weekOf(ctx, q, businessID, b, loc, outlets)
		if err != nil {
			return err
		}
		if len(dst.Entries) > 0 && !overwrite {
			return api.ErrWeekNotEmpty.WithDetail("Minggu %s sudah punya %d jadwal. Kirim overwrite untuk menimpanya.", to, len(dst.Entries))
		}
		today, _ := parseDate(s.now().In(loc).Format(dateLayout))
		if b.AddDate(0, 0, 6).Before(today) {
			return api.ErrScheduleInPast.WithDetail("Minggu %s sudah lewat seluruhnya.", to)
		}
		if err := q.DeleteSchedules(ctx, store.DeleteSchedulesParams{
			BusinessID: businessID, FromDate: maxDate(b, today), ToDate: b.AddDate(0, 0, 6), MembershipIds: staffIDs(dst.Staff),
		}); err != nil {
			return fmt.Errorf("attendance clear week: %w", err)
		}
		shift := int(b.Sub(a) / (24 * time.Hour))
		for _, e := range src.Entries {
			d, _ := parseDate(e.Date)
			date := d.AddDate(0, 0, shift)
			if date.Before(today) {
				continue // a day that passed keeps its schedule
			}
			if err := q.UpsertSchedule(ctx, store.UpsertScheduleParams{
				ID: scheduleID(businessID, e.MembershipID, date.Format(dateLayout)), BusinessID: businessID, MembershipID: e.MembershipID,
				WorkDate: date, StartTime: e.Start, EndTime: e.End,
			}); err != nil {
				return fmt.Errorf("attendance copy schedule: %w", err)
			}
		}
		out, err = weekOf(ctx, q, businessID, b, loc, outlets)
		return err
	})
	return out, err
}

func trimReason(r string) (string, error) {
	r = strings.TrimSpace(r)
	if n := len([]rune(r)); n < 1 || n > api.MaxReasonLen {
		return "", badRequest("Alasan koreksi 1 sampai %d huruf.", api.MaxReasonLen)
	}
	return r, nil
}

func maxDate(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// pastGuard returns the schedules of the days of the week that already passed ("membership+date" -> "HH:MM-HH:MM"):
// a day that passed was judged against its schedule, so it can only be resent unchanged.
func pastGuard(ctx context.Context, q *store.Queries, businessID uuid.UUID, start, today time.Time, staff []api.Staff) (map[string]string, error) {
	out := map[string]string{}
	if !start.Before(today) {
		return out, nil
	}
	last := start.AddDate(0, 0, 6)
	if today.Before(last) {
		last = today.AddDate(0, 0, -1)
	}
	rows, err := q.ListSchedules(ctx, store.ListSchedulesParams{BusinessID: businessID, FromDate: start, ToDate: last})
	if err != nil {
		return nil, err
	}
	visible := map[uuid.UUID]bool{}
	for _, p := range staff {
		visible[p.ID] = true
	}
	for _, r := range rows {
		if visible[r.MembershipID] {
			out[r.MembershipID.String()+r.WorkDate.Format(dateLayout)] = r.StartTime + "-" + r.EndTime
		}
	}
	return out, nil
}
