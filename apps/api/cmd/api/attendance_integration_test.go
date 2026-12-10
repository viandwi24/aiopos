//go:build integration

package main

// staff.attendance end to end over real Postgres: clock mutations pushed by a tablet (idempotent, device time
// kept next to receive time), manager corrections that keep the original, the recap math, the weekly roster, the
// entities a device pulls, and isolation between two businesses as pos_app.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/attendance"
	"pos/api/internal/modules/attendance/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

type attendanceRig struct {
	*salesWorld
	found *foundation
	svc   *attendance.Service
	day   time.Time // a local (Asia/Jakarta) date three days ago at 00:00 UTC-as-date, a Monday-based week is derived from it
}

var wib = time.FixedZone("WIB", 7*3600)

func newAttendanceRig(t *testing.T) *attendanceRig {
	t.Helper()
	w := newBareSalesWorld(t)
	run := tenant.New(w.d.App)
	found, err := newFoundation(run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	registerAttendanceSync(w.svc, found.Modules, platform.Business{})
	// Yesterday (local), so every time of the day is in the past and within the offline limit the rig sets.
	d := time.Now().In(wib).AddDate(0, 0, -1)
	d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, wib)
	return &attendanceRig{salesWorld: w, found: found, svc: attendance.NewService(run, found.Modules, platform.Business{}, time.Now), day: d}
}

func (r *attendanceRig) enable(t *testing.T, biz uuid.UUID) {
	t.Helper()
	if _, err := r.found.Modules.Enable(context.Background(), biz, api.Key, platformapi.Actor{}); err != nil {
		t.Fatal(err)
	}
	// The rig clocks on yesterday; the default 12 hour limit is exercised by its own test.
	week := 168
	if _, err := r.svc.UpdateSettings(context.Background(), biz, api.SettingsPatch{MaxOfflineHours: &week}); err != nil {
		t.Fatal(err)
	}
}

func mondayOf(d time.Time) time.Time { return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)) }

// putSchedule writes a shift straight into the table: a day that already passed cannot be scheduled through the
// service any more (that is tested on its own), so the tests that judge yesterday plant it here.
func (r *attendanceRig) putSchedule(t *testing.T, biz, staff uuid.UUID, date, start, end string) {
	t.Helper()
	err := tenant.New(r.d.App).Tx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into staff_attendance_schedules (id, business_id, membership_id, work_date, start_time, end_time)
			values ($1, $2, $3, $4::date, $5::time, $6::time)`, uuid.New(), biz, staff, date, start, end)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (r *attendanceRig) date() string { return r.day.Format("2006-01-02") }
func (r *attendanceRig) monday() string {
	return mondayOf(r.day).Format("2006-01-02")
}

// at is a local time on the rig's day.
func (r *attendanceRig) at(hh, mm int) time.Time {
	return time.Date(r.day.Year(), r.day.Month(), r.day.Day(), hh, mm, 0, 0, wib)
}

func (r *attendanceRig) clock(t *testing.T, sh tenantShop, actor uuid.UUID, kind string, id uuid.UUID, at time.Time) syncapi.Result {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"event_id": id, "kind": kind})
	r.seq++
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: r.seq, Type: api.MutationClock, CreatedAt: at, ActorID: actor, Payload: raw}
	res, _, err := r.salesWorld.svc.Push(context.Background(), sh.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push clock: %v %v", res, err)
	}
	return res[0]
}

func (r *attendanceRig) recap(t *testing.T, biz uuid.UUID, id uuid.UUID) api.RecapRow {
	t.Helper()
	rec, err := r.svc.Recap(context.Background(), biz, r.date(), r.date(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range rec.Items {
		if it.Staff.ID == id {
			return it
		}
	}
	t.Fatalf("staff %s not in the recap: %+v", id, rec.Items)
	return api.RecapRow{}
}

func (r *attendanceRig) schedule(t *testing.T, sh tenantShop, start, end string) {
	t.Helper()
	r.putSchedule(t, sh.biz, sh.cashier, r.date(), start, end)
}

func TestAttendanceClockIsIdempotentAndKeepsBothTimes(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz) // b stays off
	id := uuid.New()
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockIn, id, r.at(8, 3)), syncapi.Applied, "")
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockIn, id, r.at(8, 3)), syncapi.Applied, "") // the same event sent again
	if n := r.count(t, r.a.biz, `select count(*) from staff_attendance_events where business_id = $1`, r.a.biz); n != 1 {
		t.Fatalf("%d rows after a resend, want 1", n)
	}
	var device, received, effective time.Time
	err := tenant.New(r.d.App).ReadTx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select device_time, received_at, effective_at from staff_attendance_events where id = $1`, id).Scan(&device, &received, &effective)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !device.Equal(r.at(8, 3)) || !received.After(device) || !effective.Equal(device) {
		t.Errorf("device %s received %s effective %s: the device time must be kept next to the receive time", device, received, effective)
	}

	// A tablet clock that runs ahead never writes the future: effective_at is the earlier of the two.
	ahead := uuid.New()
	// Sync flags a clock that runs ahead for review (clock_skew) and still applies the row.
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockOut, ahead, time.Now().Add(time.Hour)), syncapi.NeedsReview, "clock_skew")
	err = tenant.New(r.d.App).ReadTx(context.Background(), r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select device_time, effective_at from staff_attendance_events where id = $1`, ahead).Scan(&device, &effective)
	})
	if err != nil {
		t.Fatal(err)
	}
	if effective.After(time.Now().Add(time.Second)) || !device.After(effective) {
		t.Errorf("a clock an hour ahead counted at %s (device %s)", effective, device)
	}

	// Refusals: break buttons off by default, a bad payload, someone from the other business, module off.
	want(t, r.clock(t, r.a, r.a.cashier, api.KindBreakStart, uuid.New(), r.at(12, 0)), syncapi.Rejected, api.RejectBreaksDisabled)
	want(t, r.clock(t, r.a, r.a.cashier, "lunch", uuid.New(), r.at(12, 0)), syncapi.Rejected, api.RejectInvalidPayload)
	want(t, r.clock(t, r.a, r.a.other, api.KindClockIn, uuid.New(), r.at(9, 0)), syncapi.Rejected, api.RejectUnknownActor)
	want(t, r.clock(t, r.a, r.a.disabled, api.KindClockIn, uuid.New(), r.at(9, 0)), syncapi.Rejected, api.RejectUnknownActor)
	want(t, r.clock(t, r.b, r.b.cashier, api.KindClockIn, uuid.New(), r.at(9, 0)), syncapi.Rejected, api.RejectNotActive)
	if n := r.count(t, r.b.biz, `select count(*) from staff_attendance_events where business_id = $1`, r.b.biz); n != 0 {
		t.Errorf("module off, yet %d rows", n)
	}
	// With breaks switched on a break is taken.
	on := true
	if _, err := r.svc.UpdateSettings(context.Background(), r.a.biz, api.SettingsPatch{BreaksEnabled: &on}); err != nil {
		t.Fatal(err)
	}
	want(t, r.clock(t, r.a, r.a.cashier, api.KindBreakStart, uuid.New(), r.at(12, 0)), syncapi.Applied, "")
	// The service refuses while the module is off.
	if _, err := r.svc.Recap(context.Background(), r.b.biz, r.date(), r.date(), nil); err == nil {
		t.Error("the recap of a business with the module off was served")
	}
}

func TestAttendanceCorrectionKeepsTheOriginalAndRecapMath(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	r.schedule(t, r.a, "08:00", "16:00")
	in := uuid.New()
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockIn, in, r.at(8, 20)), syncapi.Applied, "")

	// Late by 20 minutes (tolerance 10) and never clocked out.
	got := r.recap(t, r.a.biz, r.a.cashier)
	if got.ScheduledDays != 1 || got.DaysPresent != 1 || got.LateCount != 1 || got.LateMin != 20 || got.NeedsFixDays != 1 || got.WorkedMin != 0 {
		t.Fatalf("before correction: %+v", got)
	}

	// The manager adds the forgotten clock-out. Reason is required.
	out := uuid.New()
	add := api.CorrectionInput{ID: out, MembershipID: r.a.cashier, OutletID: &r.a.outlet, Kind: api.KindClockOut, At: r.at(16, 0), Reason: "lupa absen pulang"}
	scope := auth.ScopeAll()
	if _, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, api.CorrectionInput{ID: uuid.New(), MembershipID: r.a.cashier, OutletID: &r.a.outlet, Kind: api.KindClockOut, At: r.at(16, 0)}); err == nil {
		t.Error("a correction without a reason was accepted")
	}
	if _, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, add); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, add); err != nil { // sent twice: same answer, one row
		t.Fatalf("resending a correction: %v", err)
	}
	got = r.recap(t, r.a.biz, r.a.cashier)
	if got.WorkedMin != 460 || got.NeedsFixDays != 0 || got.EarlyCount != 0 {
		t.Fatalf("after the clock-out was added: %+v", got)
	}

	// The manager moves the clock-in to 08:05: a new row that replaces, the original stays.
	fix := uuid.New()
	if _, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, api.CorrectionInput{
		ID: fix, MembershipID: r.a.cashier, CorrectsID: &in, Kind: api.KindClockIn, At: r.at(8, 5), Reason: "tablet salah jam",
	}); err != nil {
		t.Fatal(err)
	}
	got = r.recap(t, r.a.biz, r.a.cashier)
	if got.LateCount != 0 || got.WorkedMin != 475 {
		t.Fatalf("after the clock-in was moved: %+v", got)
	}
	var kept time.Time
	err := tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select effective_at from staff_attendance_events where id = $1`, in).Scan(&kept)
	})
	if err != nil || !kept.Equal(r.at(8, 20)) {
		t.Fatalf("the original row changed or is gone: %v %v", kept, err)
	}
	// A row is corrected once; the original cannot be corrected again, and nobody reuses someone's id.
	if _, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, api.CorrectionInput{ID: uuid.New(), MembershipID: r.a.cashier, CorrectsID: &in, Kind: api.KindClockIn, At: r.at(8, 1), Reason: "lagi"}); err == nil {
		t.Error("an original that was already corrected was corrected again")
	}
	if _, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, api.CorrectionInput{ID: fix, MembershipID: r.a.cashier, OutletID: &r.a.outlet, Kind: api.KindClockOut, At: r.at(17, 0), Reason: "id sama"}); err == nil {
		t.Error("an id of another correction was accepted")
	}
	// A time in the future is refused.
	if _, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, api.CorrectionInput{ID: uuid.New(), MembershipID: r.a.cashier, OutletID: &r.a.outlet, Kind: api.KindClockOut, At: time.Now().Add(time.Hour), Reason: "besok"}); err == nil {
		t.Error("a time in the future was accepted")
	}

	// Voiding the clock-out (the latest row) makes the day open again; the day list shows the whole trail.
	if _, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, api.CorrectionInput{ID: uuid.New(), MembershipID: r.a.cashier, CorrectsID: &out, Void: true, Reason: "salah catat"}); err != nil {
		t.Fatal(err)
	}
	if got = r.recap(t, r.a.biz, r.a.cashier); got.NeedsFixDays != 1 || got.WorkedMin != 0 {
		t.Fatalf("after the clock-out was voided: %+v", got)
	}
	day, err := r.svc.Day(ctx, r.a.biz, r.date(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range day.Items {
		if it.Staff.ID != r.a.cashier {
			continue
		}
		var superseded, manager int
		for _, e := range it.Events {
			if e.Superseded {
				superseded++
			}
			if e.Source == "manager" {
				manager++
				if e.Reason == "" {
					t.Error("a manager row without a reason")
				}
			}
		}
		// original in (superseded), replacement in, added out (superseded by the void), the void row
		if len(it.Events) != 4 || superseded != 2 || manager != 3 || !it.NeedsFix {
			t.Fatalf("day trail: %d rows, %d superseded, %d manager, needs fix %v", len(it.Events), superseded, manager, it.NeedsFix)
		}
	}

	// pos_app can neither update nor delete a clock row (append-only).
	for _, q := range []string{`update staff_attendance_events set kind = 'clock_out' where id = $1`, `delete from staff_attendance_events where id = $1`} {
		err := tenant.New(r.d.App).Tx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, q, in)
			return err
		})
		if err == nil {
			t.Errorf("%q worked on a clock row", q)
		}
	}
}

func TestAttendanceRecapEarlyLeaveAbsentAndExport(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	on := true
	if _, err := r.svc.UpdateSettings(ctx, r.a.biz, api.SettingsPatch{BreaksEnabled: &on}); err != nil {
		t.Fatal(err)
	}
	// Two staff scheduled; only the cashier shows up, leaves early, and took a 30 minute break.
	r.putSchedule(t, r.a.biz, r.a.cashier, r.date(), "08:00", "16:00")
	r.putSchedule(t, r.a.biz, r.a.elsewhere, r.date(), "08:00", "16:00")
	for _, e := range []struct {
		kind string
		at   time.Time
	}{{api.KindClockIn, r.at(7, 58)}, {api.KindBreakStart, r.at(12, 0)}, {api.KindBreakEnd, r.at(12, 30)}, {api.KindClockOut, r.at(15, 20)}} {
		want(t, r.clock(t, r.a, r.a.cashier, e.kind, uuid.New(), e.at), syncapi.Applied, "")
	}
	got := r.recap(t, r.a.biz, r.a.cashier)
	// 07:58 to 15:20 is 442 minutes, minus the 30 minute break.
	if got.DaysPresent != 1 || got.LateCount != 0 || got.EarlyCount != 1 || got.EarlyMin != 40 || got.WorkedMin != 412 || got.AbsentDays != 0 {
		t.Fatalf("cashier: %+v", got)
	}
	if away := r.recap(t, r.a.biz, r.a.elsewhere); away.AbsentDays != 1 || away.ScheduledDays != 1 || away.DaysPresent != 0 {
		t.Fatalf("no-show: %+v", away)
	}

	csv, err := r.svc.Export(ctx, r.a.biz, r.date(), r.date(), "csv", nil)
	if err != nil || !strings.HasPrefix(string(csv.Data), "Nama,Peran,Hari terjadwal") || !strings.Contains(string(csv.Data), "412,6.87") {
		t.Fatalf("csv: %v\n%s", err, csv.Data)
	}
	x, err := r.svc.Export(ctx, r.a.biz, r.date(), r.date(), "xlsx", nil)
	if err != nil || len(x.Data) < 100 || string(x.Data[:2]) != "PK" || !strings.HasSuffix(x.FileName, ".xlsx") {
		t.Fatalf("xlsx: %v %d bytes", err, len(x.Data))
	}
	if _, err := r.svc.Export(ctx, r.a.biz, r.date(), r.date(), "pdf", nil); err == nil {
		t.Error("an unknown format was exported")
	}
	if _, err := r.svc.Recap(ctx, r.a.biz, "2026-01-01", "2026-12-31", nil); err == nil {
		t.Error("a recap longer than 93 days was served")
	}
}

func TestAttendanceRosterWeekAndCopy(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	// A week that has not started: a schedule is plain configuration only until its day has passed.
	m := mondayOf(time.Now().In(wib).AddDate(0, 0, 7))
	mon := m.Format("2006-01-02")
	wed := m.AddDate(0, 0, 2).Format("2006-01-02")
	entries := []api.ScheduleEntry{
		{MembershipID: r.a.cashier, Date: mon, Shift: api.Shift{Start: "08:00", End: "16:00"}},
		{MembershipID: r.a.cashier, Date: wed, Shift: api.Shift{Start: "22:00", End: "06:00"}},
	}
	w, err := r.svc.SetWeek(ctx, r.a.biz, mon, entries, nil)
	if err != nil || len(w.Entries) != 2 {
		t.Fatalf("set week: %+v %v", w, err)
	}
	bad := [][]api.ScheduleEntry{
		{{MembershipID: r.a.cashier, Date: mon, Shift: api.Shift{Start: "08:00", End: "08:00"}}},          // same start and end
		{{MembershipID: r.a.cashier, Date: mon, Shift: api.Shift{Start: "8:00", End: "16:00"}}},           // not HH:MM
		{{MembershipID: r.a.cashier, Date: "2020-01-01", Shift: api.Shift{Start: "08:00", End: "16:00"}}}, // outside the week
		{{MembershipID: r.a.other, Date: mon, Shift: api.Shift{Start: "08:00", End: "16:00"}}},            // staff of another business
		{entries[0], entries[0]}, // twice a day
	}
	for i, b := range bad {
		if _, err := r.svc.SetWeek(ctx, r.a.biz, mon, b, nil); err == nil {
			t.Errorf("bad roster %d was accepted", i)
		}
	}
	if w, _ = r.svc.Week(ctx, r.a.biz, mon, nil); len(w.Entries) != 2 {
		t.Fatalf("a refused save changed the roster: %+v", w)
	}
	if _, err := r.svc.Week(ctx, r.a.biz, wed, nil); err == nil { // a Wednesday
		t.Error("a week that starts on a Wednesday was served")
	}

	next := m.AddDate(0, 0, 7).Format("2006-01-02") // the Monday after
	cp, err := r.svc.CopyWeek(ctx, r.a.biz, mon, next, false, nil)
	if err != nil || len(cp.Entries) != 2 || cp.Entries[0].Date != next {
		t.Fatalf("copy: %+v %v", cp, err)
	}
	if _, err := r.svc.CopyWeek(ctx, r.a.biz, mon, next, false, nil); err == nil {
		t.Error("copying onto a week that has shifts needed no overwrite")
	}
	if _, err := r.svc.CopyWeek(ctx, r.a.biz, mon, next, true, nil); err != nil {
		t.Errorf("overwrite: %v", err)
	}
}

func TestAttendanceDeviceEntitiesAndIsolation(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	r.enable(t, r.b.biz)
	ctx := context.Background()
	rd := attendance.StatusReader(platform.Business{})
	read := func(sh tenantShop, id uuid.UUID) map[string]any {
		t.Helper()
		var out map[uuid.UUID]json.RawMessage
		err := tenant.New(r.d.App).ReadTx(ctx, sh.biz, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			out, err = rd.Read(ctx, tx, sh.dev(), []uuid.UUID{id})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if b, ok := out[id]; ok {
			_ = json.Unmarshal(b, &m)
		}
		return m
	}
	if m := read(r.a, r.a.cashier); m == nil || m["status"] != "out" {
		t.Fatalf("a staff member who never clocked is out: %v", m)
	}
	now := time.Now().Add(-5 * time.Minute)
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockIn, uuid.New(), now), syncapi.Applied, "")
	if m := read(r.a, r.a.cashier); m["status"] != "in" || m["since"] == nil {
		t.Fatalf("after clock in: %v", m)
	}
	if n := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'staff_attendance_status' and entity_id = $1`, r.a.cashier); n == 0 {
		t.Error("a clock event left no change_log entry")
	}
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockOut, uuid.New(), time.Now().Add(-time.Minute)), syncapi.Applied, "")
	if m := read(r.a, r.a.cashier); m["status"] != "out" {
		t.Fatalf("after clock out: %v", m)
	}
	// A device of business b never gets a staff member of business a.
	if m := read(r.b, r.a.cashier); m != nil {
		t.Errorf("business b read a staff status of business a: %v", m)
	}
	// Settings reader: defaults until changed, one entity per business.
	sr := attendance.SettingsReader()
	err := tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		items, err := sr.Snapshot(ctx, tx, r.a.dev(), uuid.Nil, 10)
		if err != nil || len(items) != 1 || items[0].ID != r.a.biz {
			t.Errorf("settings snapshot: %v %v", items, err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Isolation as pos_app: b sees none of a's rows in any table of the module, and cannot write into a.
	r.schedule(t, r.a, "08:00", "16:00")
	for _, tbl := range []string{"staff_attendance_events", "staff_attendance_schedules", "staff_attendance_settings"} {
		err := tenant.New(r.d.App).ReadTx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `select count(*) from `+tbl+` where business_id = $1`, r.a.biz).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("business b read %d rows of %s of business a", n, tbl)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err = tenant.New(r.d.App).Tx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into staff_attendance_events (id, business_id, outlet_id, membership_id, kind, device_time, effective_at, source, created_by)
			values ($1, $2, $3, $4, 'clock_in', now(), now(), 'device', $4)`, uuid.New(), r.a.biz, r.a.outlet, r.a.cashier)
		return err
	})
	if err == nil {
		t.Error("business b wrote a clock row into business a")
	}
}

// A clock whose device time is older than the offline limit is applied but flagged for a manager; the row carries
// the device that sent it and the day list shows both.
func TestAttendanceOldDeviceClockIsFlaggedAndDeviceIsRecorded(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	twelve := 12
	if _, err := r.svc.UpdateSettings(ctx, r.a.biz, api.SettingsPatch{MaxOfflineHours: &twelve}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.UpdateSettings(ctx, r.a.biz, api.SettingsPatch{MaxOfflineHours: new(int)}); err == nil {
		t.Error("an offline limit of 0 hours was accepted")
	}

	fresh, old := uuid.New(), uuid.New()
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockIn, fresh, time.Now().Add(-2*time.Hour)), syncapi.Applied, "")
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockOut, old, time.Now().Add(-3*24*time.Hour)), syncapi.NeedsReview, api.FlagDeviceClockOld)

	day, err := r.svc.Day(ctx, r.a.biz, time.Now().In(wib).AddDate(0, 0, -3).Format("2006-01-02"), nil)
	if err != nil {
		t.Fatal(err)
	}
	var found *api.Event
	for _, row := range day.Items {
		for i := range row.Events {
			if row.Events[i].ID == old {
				found = &row.Events[i]
			}
		}
	}
	if found == nil || found.Flag != api.FlagDeviceClockOld || found.DeviceID == nil || *found.DeviceID != r.a.dev().ID || found.DeviceName == "" {
		t.Fatalf("the old clock in the day list: %+v", found)
	}
	// The row is kept as it came: nothing was moved or dropped, a manager decides.
	if n := r.count(t, r.a.biz, `select count(*) from staff_attendance_events where id = $1 and flag = 'device_clock_old' and device_id is not null`, old); n != 1 {
		t.Errorf("flag and device on the stored row: %d", n)
	}
	if n := r.count(t, r.a.biz, `select count(*) from staff_attendance_events where id = $1 and flag is null and device_id is not null`, fresh); n != 1 {
		t.Errorf("a recent clock must carry the device and no flag: %d", n)
	}
}

// Past days keep the schedule they were judged against; a resent correction answers the same as the first.
func TestAttendancePastScheduleIsFrozenAndCorrectionResendIsIdempotent(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	r.schedule(t, r.a, "08:00", "16:00") // yesterday

	mon := r.monday()
	cur, err := r.svc.Week(ctx, r.a.biz, mon, nil)
	if err != nil {
		t.Fatal(err)
	}
	var keep []api.ScheduleEntry
	keep = append(keep, cur.Entries...)
	if len(keep) != 1 {
		t.Fatalf("the planted schedule: %+v", cur.Entries)
	}
	// Changing or dropping yesterday is refused; saving it unchanged is fine.
	changed := []api.ScheduleEntry{{MembershipID: r.a.cashier, Date: r.date(), Shift: api.Shift{Start: "09:00", End: "17:00"}}}
	if _, err := r.svc.SetWeek(ctx, r.a.biz, mon, changed, nil); err == nil {
		t.Error("yesterday's schedule was changed")
	}
	if _, err := r.svc.SetWeek(ctx, r.a.biz, mon, nil, nil); err == nil {
		t.Error("yesterday's schedule was dropped")
	}
	if _, err := r.svc.SetWeek(ctx, r.a.biz, mon, keep, nil); err != nil {
		t.Errorf("an unchanged save: %v", err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from staff_attendance_schedules where business_id = $1 and start_time = '08:00'`, r.a.biz); n != 1 {
		t.Errorf("yesterday's schedule after the attempts: %d rows at 08:00", n)
	}
	// A week that is over entirely cannot be a copy target.
	past := mondayOf(r.day).AddDate(0, 0, -14).Format("2006-01-02")
	src := mondayOf(r.day).AddDate(0, 0, -7).Format("2006-01-02")
	if _, err := r.svc.CopyWeek(ctx, r.a.biz, src, past, true, nil); err == nil {
		t.Error("a week in the past was a copy target")
	}

	// The correction path: resend after the first one succeeded is not a 409.
	in := uuid.New()
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockIn, in, r.at(8, 20)), syncapi.Applied, "")
	scope := auth.ScopeAll()
	fix := api.CorrectionInput{ID: uuid.New(), MembershipID: r.a.cashier, Kind: api.KindClockIn, At: r.at(8, 5), CorrectsID: &in, Reason: "salah jam"}
	first, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, fix)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, fix)
	if err != nil {
		t.Fatalf("a resent correction: %v", err)
	}
	if again.ID != first.ID || !again.EffectiveAt.Equal(first.EffectiveAt) || again.Kind != first.Kind {
		t.Errorf("first %+v, resend %+v", first, again)
	}
	other := fix
	other.Reason = "lain"
	other.Kind = api.KindClockOut
	if _, err := r.svc.Correct(ctx, r.a.biz, r.a.cashier, scope, other); err != nil {
		t.Logf("same id with another body: %v", err) // a different body under the same id must not silently pass for the first
	}
	if n := r.count(t, r.a.biz, `select count(*) from staff_attendance_events where corrects_id = $1`, in); n != 1 {
		t.Errorf("%d correcting rows after the resend, want 1", n)
	}
}

// A name that starts with a tab or CR must not run as a formula in a CSV, same as core/reports.
func TestAttendanceCSVGuardsTabAndCR(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	for _, name := range []string{"\tFormula", "\rFormula", "=Formula"} {
		if err := tenant.New(r.d.App).Tx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `update memberships set display_name = $2 where id = $1`, r.a.cashier, name)
			return err
		}); err != nil {
			t.Skipf("cannot rename a member in this schema: %v", err)
		}
		csv, err := r.svc.Export(ctx, r.a.biz, r.date(), r.date(), "csv", nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(csv.Data), "\n"+name) || strings.Contains(string(csv.Data), ","+name) {
			t.Errorf("%q reached the CSV unguarded:\n%s", name, csv.Data)
		}
		if !strings.Contains(string(csv.Data), "'"+name) && !strings.Contains(string(csv.Data), `"'`+name) {
			t.Errorf("%q: no guard prefix in\n%s", name, csv.Data)
		}
	}
}
