// Package api is the public surface of the module staff.attendance (MOD-08, docs/specs/modules/
// staff-attendance.md): what the HTTP layer and the sync wiring may use. Everything else stays internal
// (module-system.md section 5).
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "staff.attendance"

// Sync names (offline-sync.md): two entities a device pulls and one mutation it pushes.
const (
	EntityStatus   = "staff_attendance_status"
	EntitySettings = "staff_attendance_settings"

	MutationClock = "staff.attendance.clock"
)

// Event kinds.
const (
	KindClockIn    = "clock_in"
	KindClockOut   = "clock_out"
	KindBreakStart = "break_start"
	KindBreakEnd   = "break_end"
)

// Status of a staff member as a device shows it.
const (
	StatusIn    = "in"
	StatusBreak = "break"
	StatusOut   = "out"
)

// FlagDeviceClockOld marks a clock whose device time was older than the offline limit when it arrived.
const FlagDeviceClockOld = "device_clock_old"

// MaxOfflineHoursLimit is the largest offline limit a manager may set (a week).
const MaxOfflineHoursLimit = 168

// Rejection codes of the mutation.
const (
	RejectInvalidPayload = "invalid_payload"
	RejectUnknownActor   = "unknown_actor"
	RejectBreaksDisabled = "breaks_disabled"
	RejectNotActive      = "module_not_active"
)

// Limits.
const (
	MaxRangeDays    = 93 // the longest recap period
	MaxToleranceMin = 120
	MaxReasonLen    = 200

	// RadiusMinM and RadiusMaxM bound the allowed distance from the outlet (metres), as Kasir Pintar offers it.
	RadiusMinM = 20
	RadiusMaxM = 300
	// MaxDistanceM is the largest distance a device may report (beyond it the value is nonsense, 422).
	MaxDistanceM = 20000000
	// MaxBulkStaff and MaxBulkDays bound one bulk schedule call.
	MaxBulkStaff = 200
	MaxBulkDays  = 93
)

// ErrNotActive is returned when the business has the module switched off.
var ErrNotActive = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")

// Problem codes of the admin API.
var (
	ErrUnknownStaff     = apperr.New(apperr.KindUnprocessable, "unknown_staff", "Staf tidak dikenal")
	ErrWeekNotMonday    = apperr.New(apperr.KindUnprocessable, "week_start_not_monday", "Minggu dimulai hari Senin")
	ErrWeekNotEmpty     = apperr.New(apperr.KindConflict, "week_not_empty", "Minggu tujuan sudah berisi jadwal")
	ErrEventNotFound    = apperr.New(apperr.KindNotFound, "event_not_found", "Catatan absensi tidak ditemukan")
	ErrAlreadyCorrected = apperr.New(apperr.KindConflict, "already_corrected", "Catatan ini sudah dikoreksi")
	ErrCorrectionIDUsed = apperr.New(apperr.KindConflict, "correction_id_taken", "ID koreksi sudah dipakai")
	ErrScheduleInPast   = apperr.New(apperr.KindUnprocessable, "schedule_in_past", "Jadwal hari yang sudah lewat tidak bisa diubah")
	ErrTimeInFuture     = apperr.New(apperr.KindUnprocessable, "time_in_future", "Waktu tidak boleh di masa depan")
	ErrUnknownOutlet    = apperr.New(apperr.KindUnprocessable, "unknown_outlet", "Outlet tidak dikenal")
)

// Settings of the module for one business; a business that never saved any has the defaults.
type Settings struct {
	LateToleranceMin  int
	EarlyToleranceMin int
	BreaksEnabled     bool
	// MaxOfflineHours: a clock whose device time is older than this when received goes to manager review.
	MaxOfflineHours int
	// RadiusM is the allowed distance (RadiusMinM..RadiusMaxM) from an outlet that has coordinates.
	RadiusM int
}

// DefaultSettings is what a business has until it changes something.
var DefaultSettings = Settings{LateToleranceMin: 10, EarlyToleranceMin: 10, BreaksEnabled: false, MaxOfflineHours: 12, RadiusM: 100}

// SettingsPatch changes some settings; nil fields stay.
type SettingsPatch struct {
	LateToleranceMin  *int
	EarlyToleranceMin *int
	BreaksEnabled     *bool
	MaxOfflineHours   *int
	RadiusM           *int
}

// Shift is the planned hours of one day, local "HH:MM". An End that is not after Start ends the next day.
type Shift struct {
	Start string
	End   string
}

// Staff is one person on the roster.
type Staff struct {
	ID   uuid.UUID
	Name string
	Role string
}

// ScheduleEntry is one staff member's shift on one local date ("2006-01-02").
type ScheduleEntry struct {
	MembershipID uuid.UUID
	Date         string
	Shift
}

// Week is a roster: the staff the caller may see and their shifts for seven days from WeekStart (a Monday).
type Week struct {
	WeekStart string
	Staff     []Staff
	Entries   []ScheduleEntry
}

// Event is one clock row as the manager sees it, originals and corrections alike.
type Event struct {
	ID            uuid.UUID
	OutletID      uuid.UUID
	Kind          string
	DeviceTime    time.Time
	ReceivedAt    time.Time
	EffectiveAt   time.Time
	Source        string // device | manager
	CorrectsID    *uuid.UUID
	Voided        bool
	Superseded    bool // a later row corrects this one
	Reason        string
	CreatedByName string
	// DeviceID and DeviceName: the paired device that sent a device row (empty for a manager row).
	DeviceID   *uuid.UUID
	DeviceName string
	// Flag is set by the server on a device row that needs a manager's look (FlagDeviceClockOld).
	Flag string
	// DistanceM and OutsideRadius: what the tablet measured against the outlet when the row was received. Both nil
	// means the location was not checked (no outlet coordinates, no permission, or a manager row).
	DistanceM     *int
	OutsideRadius *bool
}

// DayRow is one staff member on one day.
type DayRow struct {
	Staff     Staff
	Shift     *Shift
	State     string // ongoing | on_break | present | absent | scheduled | off
	FirstIn   *time.Time
	LastOut   *time.Time
	WorkedMin int
	LateMin   int
	Late      bool
	EarlyMin  int
	Early     bool
	NeedsFix  bool
	// OvertimeMin: minutes worked above the scheduled duration of the day (0 without a schedule).
	OvertimeMin int
	Events      []Event
}

// Day is the daily list.
type Day struct {
	Date     string
	Timezone string
	Settings Settings
	Items    []DayRow
}

// CorrectionInput is a manager's correction. CorrectsID set: it replaces (or, with Void, removes) that row;
// unset: it adds a row that was never recorded (a forgotten clock-out). The original stays either way.
type CorrectionInput struct {
	ID           uuid.UUID // made on the client (UUIDv7)
	MembershipID uuid.UUID
	CorrectsID   *uuid.UUID
	OutletID     *uuid.UUID // required when adding; a replacement keeps the outlet of the row it replaces
	Kind         string     // ignored when Void
	At           time.Time  // ignored when Void
	Void         bool
	Reason       string
}

// RecapRow is one staff member's totals for a period.
type RecapRow struct {
	Staff         Staff
	ScheduledDays int
	DaysPresent   int
	AbsentDays    int
	WorkedMin     int
	LateCount     int
	LateMin       int
	EarlyCount    int
	EarlyMin      int
	NeedsFixDays  int
	// OvertimeMin: minutes above the scheduled duration, summed over the days.
	OvertimeMin int
	// OutsideRadiusCount: clock rows received beyond the radius; MaxDistanceM the largest checked distance (nil: none).
	OutsideRadiusCount int
	MaxDistanceM       *int
}

// Recap is the payroll recap of a period.
type Recap struct {
	From     string
	To       string
	Timezone string
	Items    []RecapRow
}

// File is an exported recap.
type File struct {
	Data        []byte
	ContentType string
	FileName    string
}

// OutletLocation is where an outlet is (nil coordinates: not set, the location is not checked there).
type OutletLocation struct {
	OutletID  uuid.UUID
	Name      string
	Latitude  *float64
	Longitude *float64
}

// BulkSchedule applies one pattern to many staff: every listed weekday between From and To (both included).
type BulkSchedule struct {
	StaffIDs []uuid.UUID
	From     string
	To       string
	// Weekdays are ISO numbers: 1 Monday to 7 Sunday.
	Weekdays []int
	Shift
}

// BulkResult counts what a bulk apply did. Applying the same pattern again changes nothing (all Unchanged).
type BulkResult struct {
	Created   int
	Updated   int
	Unchanged int
}

// Service is the admin side of the module. Every method answers 409 module_not_active while the module is
// off. outlets limits staff and events to those outlets (nil: all); see auth.OutletScope.Filter.
type Service interface {
	Settings(ctx context.Context, businessID uuid.UUID) (Settings, error)
	UpdateSettings(ctx context.Context, businessID uuid.UUID, in SettingsPatch) (Settings, error)
	Week(ctx context.Context, businessID uuid.UUID, weekStart string, outlets []uuid.UUID) (Week, error)
	// SetWeek replaces the shifts of the seven days for the staff the caller may see.
	SetWeek(ctx context.Context, businessID uuid.UUID, weekStart string, entries []ScheduleEntry, outlets []uuid.UUID) (Week, error)
	// CopyWeek copies the shifts of one week to another (day by day). A target week that already has shifts is
	// refused (409 week_not_empty) unless overwrite is set.
	CopyWeek(ctx context.Context, businessID uuid.UUID, from, to string, overwrite bool, outlets []uuid.UUID) (Week, error)
	// BulkSchedule applies one shift pattern to many staff at once. Days before today are refused
	// (422 schedule_in_past); a staff member outside the caller's scope 422 unknown_staff.
	BulkSchedule(ctx context.Context, businessID uuid.UUID, in BulkSchedule, outlets []uuid.UUID) (BulkResult, error)
	// Locations lists the outlets the caller may see with their coordinates.
	Locations(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID) ([]OutletLocation, error)
	// SetLocation sets the coordinates of an outlet; nil latitude and longitude clear them.
	SetLocation(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, outletID uuid.UUID, lat, lng *float64) (OutletLocation, error)
	Day(ctx context.Context, businessID uuid.UUID, date string, outlets []uuid.UUID) (Day, error)
	Correct(ctx context.Context, businessID uuid.UUID, by uuid.UUID, scope auth.OutletScope, in CorrectionInput) (Event, error)
	Recap(ctx context.Context, businessID uuid.UUID, from, to string, outlets []uuid.UUID) (Recap, error)
	Export(ctx context.Context, businessID uuid.UUID, from, to, format string, outlets []uuid.UUID) (File, error)
}
