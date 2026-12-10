package attendance

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/attendance/api"
	"pos/api/internal/modules/attendance/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

// Handlers are the sync mutation handlers of the module.
type Handlers struct{ modules platform.Modules }

// NewHandlers returns the handlers main registers with core/sync.
func NewHandlers(modules platform.Modules) *Handlers { return &Handlers{modules: modules} }

// Clock is the handler of api.MutationClock: {event_id, kind}. The person who clocks is the actor of the
// mutation and the time is the device's own created_at. Trust model (ADR-0011): the PIN is checked on the paired
// device only, so the server cannot prove who stood at the tablet; it records the device on every row, flags a
// device time older than the offline limit for a manager, and the manager corrects or voids in the day list.
func (h *Handlers) Clock() syncapi.Handler { return syncapi.HandlerFunc(h.clock) }

type clockIn struct {
	EventID uuid.UUID `json:"event_id"`
	Kind    string    `json:"kind"`
	// DistanceM is what the tablet measured from itself to the outlet (whole metres), sent only when the staff
	// member allowed location. Raw coordinates never leave the tablet.
	DistanceM *int `json:"distance_m,omitempty"`
}

func (h *Handlers) clock(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
	var in clockIn
	if err := json.Unmarshal(m.Payload, &in); err != nil || in.EventID == uuid.Nil || !validKind(in.Kind) {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi mutasi absensi tidak valid",
			"event_id dan kind (clock_in, clock_out, break_start, break_end) wajib.")
	}
	if in.DistanceM != nil && (*in.DistanceM < 0 || *in.DistanceM > api.MaxDistanceM) {
		return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Jarak absensi tidak valid",
			"distance_m harus 0 sampai %d meter.", api.MaxDistanceM)
	}
	on, err := h.modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !on[api.Key] {
		return syncapi.Verdict{}, reject(api.RejectNotActive, "Modul absensi belum aktif", "Nyalakan modul Absensi dan jadwal lebih dulu.")
	}
	q := store.New(tx)
	ok, err := q.IsMemberAt(ctx, store.IsMemberAtParams{BusinessID: d.BusinessID, ID: m.ActorID, OutletID: d.OutletID})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if !ok {
		return syncapi.Verdict{}, reject(api.RejectUnknownActor, "Pelaku tidak boleh bekerja di outlet ini",
			"actor_id %s bukan staf aktif di outlet ini.", m.ActorID)
	}
	set, err := loadSettings(ctx, q, d.BusinessID)
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if in.Kind == api.KindBreakStart || in.Kind == api.KindBreakEnd {
		if !set.BreaksEnabled {
			return syncapi.Verdict{}, reject(api.RejectBreaksDisabled, "Istirahat belum dinyalakan", "Nyalakan istirahat di pengaturan absensi.")
		}
	}
	now := time.Now().UTC()
	at := m.CreatedAt.UTC()
	if at.IsZero() {
		at = now
	}
	// Trust model (ADR-0011): the PIN is checked on the paired device, so the server believes the device about who
	// and when, within limits. A device time older than the offline limit is applied but flagged for a manager.
	var flag string
	if now.Sub(at) > time.Duration(set.MaxOfflineHours)*time.Hour {
		flag = api.FlagDeviceClockOld
	}
	// Location: checked only when the outlet has coordinates and the tablet sent a distance. The row keeps the
	// distance and whether it was beyond the radius now (exactly at the radius is inside); nothing else.
	var distance pgtype.Int4
	var outside pgtype.Bool
	if in.DistanceM != nil {
		if _, err := q.GetOutletLocation(ctx, store.GetOutletLocationParams{BusinessID: d.BusinessID, OutletID: d.OutletID}); err == nil {
			distance = pgtype.Int4{Int32: int32(*in.DistanceM), Valid: true}
			outside = pgtype.Bool{Bool: *in.DistanceM > set.RadiusM, Valid: true}
		} else if !isNoRows(err) {
			return syncapi.Verdict{}, err
		}
	}
	// The same event id again (a resend) changes nothing: the insert skips it.
	_, err = q.InsertDeviceEvent(ctx, store.InsertDeviceEventParams{
		ID: in.EventID, BusinessID: d.BusinessID, OutletID: d.OutletID, DeviceID: uuid.NullUUID{UUID: d.ID, Valid: true},
		MembershipID: m.ActorID, Kind: in.Kind, DeviceTime: at, Flag: pgtype.Text{String: flag, Valid: flag != ""},
		DistanceM: distance, OutsideRadius: outside,
	})
	if err != nil {
		return syncapi.Verdict{}, err
	}
	if flag != "" {
		return syncapi.Verdict{NeedsReview: true, Code: flag}, nil
	}
	return syncapi.Verdict{}, nil
}

// statusWindow is how far back a device's status looks: longer than the longest open session.
const statusWindow = 48 * time.Hour

// StatusReader serves api.EntityStatus to devices: who is clocked in, since when, and today's shift, one
// entity per staff member (id = the membership). Business wide: any device sees who is in.
func StatusReader(business platform.Business) syncapi.Reader {
	return statusReader{business: business, now: time.Now}
}

type statusReader struct {
	business platform.Business
	now      func() time.Time
}

type statusData struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Status     string     `json:"status"`
	Since      *time.Time `json:"since"`
	ShiftStart *string    `json:"shift_start"`
	ShiftEnd   *string    `json:"shift_end"`
}

func (r statusReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	out := make(map[uuid.UUID]json.RawMessage, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	q := store.New(tx)
	tz, err := r.business.Timezone(tenant.WithBusiness(ctx, d.BusinessID), tx)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, err
	}
	members, err := q.ReadMembers(ctx, store.ReadMembersParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	now := r.now().UTC()
	rows, err := q.ListEvents(ctx, store.ListEventsParams{BusinessID: d.BusinessID, FromAt: now.Add(-statusWindow), ToAt: now.Add(time.Hour), Ids: ids})
	if err != nil {
		return nil, err
	}
	byStaff := map[uuid.UUID][]store.ListEventsRow{}
	for _, e := range rows {
		byStaff[e.MembershipID] = append(byStaff[e.MembershipID], e)
	}
	today := now.In(loc)
	day, _ := time.Parse(dateLayout, today.Format(dateLayout))
	sch, err := q.ListSchedules(ctx, store.ListSchedulesParams{BusinessID: d.BusinessID, FromDate: day, ToDate: day})
	if err != nil {
		return nil, err
	}
	shift := map[uuid.UUID]store.ListSchedulesRow{}
	for _, s := range sch {
		shift[s.MembershipID] = s
	}
	for _, mb := range members {
		data := statusData{ID: mb.ID, Name: mb.DisplayName, Status: api.StatusOut}
		ss := pair(effective(byStaff[mb.ID]), now)
		if n := len(ss); n > 0 {
			last := ss[n-1]
			switch {
			case last.ongoing && !last.breakStart.IsZero():
				data.Status, data.Since = api.StatusBreak, utcPtr(last.breakStart)
			case last.ongoing:
				data.Status, data.Since = api.StatusIn, utcPtr(last.in)
			default:
				data.Since = utcPtr(last.out)
			}
		}
		if s, ok := shift[mb.ID]; ok {
			st, en := s.StartTime, s.EndTime
			data.ShiftStart, data.ShiftEnd = &st, &en
		}
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		out[mb.ID] = b
	}
	return out, nil
}

func (r statusReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	ids, err := store.New(tx).SnapshotStatusIDs(ctx, store.SnapshotStatusIDsParams{
		BusinessID: d.BusinessID, Since: r.now().UTC().Add(-statusWindow), After: after, Lim: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	return items(ids, func() (map[uuid.UUID]json.RawMessage, error) { return r.Read(ctx, tx, d, ids) })
}

// SettingsReader serves api.EntitySettings to devices: the one settings row of the business (id = the
// business), so the cashier knows whether to offer break buttons.
func SettingsReader() syncapi.Reader { return settingsReader{} }

type settingsReader struct{}

type settingsData struct {
	ID                uuid.UUID `json:"id"`
	LateToleranceMin  int       `json:"late_tolerance_min"`
	EarlyToleranceMin int       `json:"early_tolerance_min"`
	BreaksEnabled     bool      `json:"breaks_enabled"`
	// RadiusM and the outlet coordinates of the device's own outlet: the tablet measures the distance itself.
	// Null coordinates: the location is not checked at this outlet.
	RadiusM         int      `json:"radius_m"`
	OutletLatitude  *float64 `json:"outlet_latitude"`
	OutletLongitude *float64 `json:"outlet_longitude"`
}

func (settingsReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	out := map[uuid.UUID]json.RawMessage{}
	for _, id := range ids {
		if id != d.BusinessID {
			continue
		}
		s, err := loadSettings(ctx, store.New(tx), d.BusinessID)
		if err != nil {
			return nil, err
		}
		data := settingsData{ID: d.BusinessID, LateToleranceMin: s.LateToleranceMin, EarlyToleranceMin: s.EarlyToleranceMin, BreaksEnabled: s.BreaksEnabled, RadiusM: s.RadiusM}
		if loc, err := store.New(tx).GetOutletLocation(ctx, store.GetOutletLocationParams{BusinessID: d.BusinessID, OutletID: d.OutletID}); err == nil {
			data.OutletLatitude, data.OutletLongitude = &loc.Latitude, &loc.Longitude
		} else if !isNoRows(err) {
			return nil, err
		}
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		out[id] = b
	}
	return out, nil
}

func (r settingsReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	if limit < 1 || d.BusinessID.String() <= after.String() {
		return []syncapi.Item{}, nil
	}
	ids := []uuid.UUID{d.BusinessID}
	return items(ids, func() (map[uuid.UUID]json.RawMessage, error) { return r.Read(ctx, tx, d, ids) })
}

func items(ids []uuid.UUID, read func() (map[uuid.UUID]json.RawMessage, error)) ([]syncapi.Item, error) {
	if len(ids) == 0 {
		return []syncapi.Item{}, nil
	}
	data, err := read()
	if err != nil {
		return nil, err
	}
	out := make([]syncapi.Item, 0, len(ids))
	for _, id := range ids {
		if b, ok := data[id]; ok {
			out = append(out, syncapi.Item{ID: id, Data: b})
		}
	}
	return out, nil
}
