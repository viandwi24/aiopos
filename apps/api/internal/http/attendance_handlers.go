package http

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	attendance "pos/api/internal/modules/attendance/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// attendanceHandlers serves /v1/staff-attendance/* of the module staff.attendance (MOD-08). Who may call is
// the route policy's; the module-on check and every rule are the service's.
type attendanceHandlers struct {
	svc attendance.Service
}

// apiWithAttendance puts the attendance handlers over the rest of the API (see apiWithAuth).
type apiWithAttendance struct {
	gen.ServerInterface
	*attendanceHandlers
}

func attendanceCaller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return p, false
	}
	return p, true
}

// attendanceOutlets is the outlet filter for a list: the asked outlet (it must be in scope) or the scope.
func attendanceOutlets(w http.ResponseWriter, r *http.Request, p auth.Principal, asked *openapi_types.UUID) ([]uuid.UUID, bool) {
	var one *uuid.UUID
	if asked != nil {
		id := uuid.UUID(*asked)
		one = &id
	}
	outlets, err := p.Scope.Filter(one)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return nil, false
	}
	return outlets, true
}

func dayOf(d openapi_types.Date) string { return d.Format("2006-01-02") }

func toGenAttendanceSettings(s attendance.Settings) gen.AttendanceSettings {
	return gen.AttendanceSettings{LateToleranceMin: s.LateToleranceMin, EarlyToleranceMin: s.EarlyToleranceMin, BreaksEnabled: s.BreaksEnabled, MaxOfflineHours: s.MaxOfflineHours, RadiusM: s.RadiusM}
}

func toGenAttendanceStaff(s attendance.Staff) gen.AttendanceStaff {
	return gen.AttendanceStaff{Id: s.ID, Name: s.Name, Role: gen.AttendanceStaffRole(s.Role)}
}

func toGenAttendanceWeek(w attendance.Week) gen.AttendanceWeek {
	day, _ := parseDate(w.WeekStart)
	out := gen.AttendanceWeek{WeekStart: day, Staff: make([]gen.AttendanceStaff, 0, len(w.Staff)), Entries: make([]gen.AttendanceShift, 0, len(w.Entries))}
	for _, s := range w.Staff {
		out.Staff = append(out.Staff, toGenAttendanceStaff(s))
	}
	for _, e := range w.Entries {
		d, _ := parseDate(e.Date)
		out.Entries = append(out.Entries, gen.AttendanceShift{MembershipId: e.MembershipID, Date: d, StartTime: e.Start, EndTime: e.End})
	}
	return out
}

func toGenAttendanceEvent(e attendance.Event) gen.AttendanceEvent {
	out := gen.AttendanceEvent{
		Id: e.ID, OutletId: e.OutletID, Kind: gen.AttendanceEventKind(e.Kind), DeviceTime: e.DeviceTime, ReceivedAt: e.ReceivedAt,
		EffectiveAt: e.EffectiveAt, Source: gen.AttendanceEventSource(e.Source), Voided: e.Voided, Superseded: e.Superseded, Reason: e.Reason,
	}
	if e.CorrectsID != nil {
		id := openapi_types.UUID(*e.CorrectsID)
		out.CorrectsId = &id
	}
	if e.CreatedByName != "" {
		n := e.CreatedByName
		out.CreatedByName = &n
	}
	if e.DeviceID != nil {
		id := openapi_types.UUID(*e.DeviceID)
		out.DeviceId = &id
		out.DeviceName = &e.DeviceName
	}
	out.DistanceM = e.DistanceM
	out.OutsideRadius = e.OutsideRadius
	if e.Flag != "" {
		f := gen.AttendanceEventFlag(e.Flag)
		out.Flag = &f
	}
	return out
}

func (a apiWithAttendance) GetStaffAttendanceSettings(w http.ResponseWriter, r *http.Request, _ gen.GetStaffAttendanceSettingsParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	s, err := a.svc.Settings(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenAttendanceSettings(s))
}

func (a apiWithAttendance) PatchStaffAttendanceSettings(w http.ResponseWriter, r *http.Request, _ gen.PatchStaffAttendanceSettingsParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	var in gen.PatchStaffAttendanceSettingsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.UpdateSettings(r.Context(), p.BusinessID, attendance.SettingsPatch{
		LateToleranceMin: in.LateToleranceMin, EarlyToleranceMin: in.EarlyToleranceMin, BreaksEnabled: in.BreaksEnabled, MaxOfflineHours: in.MaxOfflineHours, RadiusM: in.RadiusM,
	})
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toGenAttendanceSettings(s))
}

func (a apiWithAttendance) GetStaffAttendanceSchedule(w http.ResponseWriter, r *http.Request, q gen.GetStaffAttendanceScheduleParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	outlets, ok := attendanceOutlets(w, r, p, nil)
	if !ok {
		return
	}
	week, err := a.svc.Week(r.Context(), p.BusinessID, dayOf(q.WeekStart), outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenAttendanceWeek(week))
}

func (a apiWithAttendance) PutStaffAttendanceSchedule(w http.ResponseWriter, r *http.Request, _ gen.PutStaffAttendanceScheduleParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutStaffAttendanceScheduleJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	outlets, ok := attendanceOutlets(w, r, p, nil)
	if !ok {
		return
	}
	entries := make([]attendance.ScheduleEntry, 0, len(in.Entries))
	for _, e := range in.Entries {
		entries = append(entries, attendance.ScheduleEntry{
			MembershipID: e.MembershipId, Date: dayOf(e.Date), Shift: attendance.Shift{Start: e.StartTime, End: e.EndTime},
		})
	}
	week, err := a.svc.SetWeek(r.Context(), p.BusinessID, dayOf(in.WeekStart), entries, outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toGenAttendanceWeek(week))
}

func (a apiWithAttendance) PostStaffAttendanceScheduleCopy(w http.ResponseWriter, r *http.Request, _ gen.PostStaffAttendanceScheduleCopyParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostStaffAttendanceScheduleCopyJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	outlets, ok := attendanceOutlets(w, r, p, nil)
	if !ok {
		return
	}
	week, err := a.svc.CopyWeek(r.Context(), p.BusinessID, dayOf(in.FromWeekStart), dayOf(in.ToWeekStart), deref(in.Overwrite), outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toGenAttendanceWeek(week))
}

func (a apiWithAttendance) GetStaffAttendanceDays(w http.ResponseWriter, r *http.Request, q gen.GetStaffAttendanceDaysParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	outlets, ok := attendanceOutlets(w, r, p, q.OutletId)
	if !ok {
		return
	}
	day, err := a.svc.Day(r.Context(), p.BusinessID, dayOf(q.Date), outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	date, _ := parseDate(day.Date)
	out := gen.AttendanceDay{Date: date, Timezone: day.Timezone, Settings: toGenAttendanceSettings(day.Settings), Items: make([]gen.AttendanceDayRow, 0, len(day.Items))}
	for _, it := range day.Items {
		row := gen.AttendanceDayRow{
			Staff: toGenAttendanceStaff(it.Staff), State: gen.AttendanceDayRowState(it.State), FirstIn: it.FirstIn, LastOut: it.LastOut,
			WorkedMin: it.WorkedMin, OvertimeMin: it.OvertimeMin, LateMin: it.LateMin, Late: it.Late, EarlyMin: it.EarlyMin, Early: it.Early, NeedsFix: it.NeedsFix,
			Events: make([]gen.AttendanceEvent, 0, len(it.Events)),
		}
		if it.Shift != nil {
			row.Shift = &struct {
				EndTime   string `json:"end_time"`
				StartTime string `json:"start_time"`
			}{EndTime: it.Shift.End, StartTime: it.Shift.Start}
		}
		for _, e := range it.Events {
			row.Events = append(row.Events, toGenAttendanceEvent(e))
		}
		out.Items = append(out.Items, row)
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithAttendance) PostStaffAttendanceCorrections(w http.ResponseWriter, r *http.Request, _ gen.PostStaffAttendanceCorrectionsParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostStaffAttendanceCorrectionsJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	c := attendance.CorrectionInput{ID: in.Id, MembershipID: in.MembershipId, Void: deref(in.Void), Reason: in.Reason}
	if in.CorrectsId != nil {
		id := uuid.UUID(*in.CorrectsId)
		c.CorrectsID = &id
	}
	if in.OutletId != nil {
		id := uuid.UUID(*in.OutletId)
		c.OutletID = &id
	}
	if in.Kind != nil {
		c.Kind = string(*in.Kind)
	}
	if in.Time != nil {
		c.At = *in.Time
	}
	if !c.Void && (in.Kind == nil || in.Time == nil) {
		httpx.WriteProblem(w, r, apperr.New(apperr.KindUnprocessable, "validation_failed", "Isian tidak valid").WithDetail("kind dan time wajib kecuali void."))
		return
	}
	e, err := a.svc.Correct(r.Context(), p.BusinessID, p.MembershipID, p.Scope, c)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusCreated, toGenAttendanceEvent(e))
}

func (a apiWithAttendance) GetStaffAttendanceRecap(w http.ResponseWriter, r *http.Request, q gen.GetStaffAttendanceRecapParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	outlets, ok := attendanceOutlets(w, r, p, q.OutletId)
	if !ok {
		return
	}
	rec, err := a.svc.Recap(r.Context(), p.BusinessID, dayOf(q.From), dayOf(q.To), outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	from, _ := parseDate(rec.From)
	to, _ := parseDate(rec.To)
	out := gen.AttendanceRecap{From: from, To: to, Timezone: rec.Timezone, Items: make([]gen.AttendanceRecapRow, 0, len(rec.Items))}
	for _, it := range rec.Items {
		out.Items = append(out.Items, gen.AttendanceRecapRow{
			Staff: toGenAttendanceStaff(it.Staff), ScheduledDays: it.ScheduledDays, DaysPresent: it.DaysPresent, AbsentDays: it.AbsentDays,
			WorkedMin: it.WorkedMin, LateCount: it.LateCount, LateMin: it.LateMin, EarlyCount: it.EarlyCount, EarlyMin: it.EarlyMin,
			NeedsFixDays: it.NeedsFixDays, OvertimeMin: it.OvertimeMin, OutsideRadiusCount: it.OutsideRadiusCount, MaxDistanceM: it.MaxDistanceM,
		})
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (a apiWithAttendance) GetStaffAttendanceRecapExport(w http.ResponseWriter, r *http.Request, q gen.GetStaffAttendanceRecapExportParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	outlets, ok := attendanceOutlets(w, r, p, q.OutletId)
	if !ok {
		return
	}
	f, err := a.svc.Export(r.Context(), p.BusinessID, dayOf(q.From), dayOf(q.To), string(deref(q.Format)), outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.FileName+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.Data)
}

func (a apiWithAttendance) PostStaffAttendanceSchedulesBulk(w http.ResponseWriter, r *http.Request, _ gen.PostStaffAttendanceSchedulesBulkParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	var in gen.PostStaffAttendanceSchedulesBulkJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	outlets, ok := attendanceOutlets(w, r, p, nil)
	if !ok {
		return
	}
	staff := make([]uuid.UUID, 0, len(in.StaffIds))
	for _, id := range in.StaffIds {
		staff = append(staff, uuid.UUID(id))
	}
	res, err := a.svc.BulkSchedule(r.Context(), p.BusinessID, attendance.BulkSchedule{
		StaffIDs: staff, From: dayOf(in.From), To: dayOf(in.To), Weekdays: in.Weekdays,
		Shift: attendance.Shift{Start: in.StartTime, End: in.EndTime},
	}, outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, gen.AttendanceBulkResult{Created: res.Created, Updated: res.Updated, Unchanged: res.Unchanged})
}

func toGenAttendanceLocation(l attendance.OutletLocation) gen.AttendanceOutletLocation {
	return gen.AttendanceOutletLocation{OutletId: l.OutletID, Name: l.Name, Latitude: l.Latitude, Longitude: l.Longitude}
}

func (a apiWithAttendance) GetStaffAttendanceLocations(w http.ResponseWriter, r *http.Request, _ gen.GetStaffAttendanceLocationsParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	outlets, ok := attendanceOutlets(w, r, p, nil)
	if !ok {
		return
	}
	list, err := a.svc.Locations(r.Context(), p.BusinessID, outlets)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.AttendanceOutletLocation, 0, len(list))
	for _, l := range list {
		items = append(items, toGenAttendanceLocation(l))
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, struct {
		Items []gen.AttendanceOutletLocation `json:"items"`
	}{items})
}

func (a apiWithAttendance) PutStaffAttendanceLocationsOutletId(w http.ResponseWriter, r *http.Request, outletID openapi_types.UUID, _ gen.PutStaffAttendanceLocationsOutletIdParams) {
	p, ok := attendanceCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutStaffAttendanceLocationsOutletIdJSONRequestBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	l, err := a.svc.SetLocation(r.Context(), p.BusinessID, p.Scope, uuid.UUID(outletID), in.Latitude, in.Longitude)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toGenAttendanceLocation(l))
}
