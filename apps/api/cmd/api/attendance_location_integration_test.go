//go:build integration

package main

// PAR-14 over real Postgres: the radius check (exactly at the limit, no outlet coordinates, no location sent),
// overtime in the recap, the bulk schedule (ten staff in one step, idempotent) and isolation of the new table as pos_app.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/platform"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/attendance"
	"pos/api/internal/modules/attendance/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// clockAt pushes a clock with the distance the tablet measured (nil: no location was sent).
func (r *attendanceRig) clockAt(t *testing.T, sh tenantShop, actor uuid.UUID, kind string, id uuid.UUID, at time.Time, distance *int) syncapi.Result {
	t.Helper()
	body := map[string]any{"event_id": id, "kind": kind}
	if distance != nil {
		body["distance_m"] = *distance
	}
	raw, _ := json.Marshal(body)
	r.seq++
	m := syncapi.Mutation{ID: uuid.New(), DeviceSeq: r.seq, Type: api.MutationClock, CreatedAt: at, ActorID: actor, Payload: raw}
	res, _, err := r.salesWorld.svc.Push(context.Background(), sh.dev(), []syncapi.Mutation{m})
	if err != nil || len(res) != 1 {
		t.Fatalf("push clock: %v %v", res, err)
	}
	return res[0]
}

func (r *attendanceRig) rowOf(t *testing.T, biz, id uuid.UUID) (distance *int, outside *bool) {
	t.Helper()
	err := tenant.New(r.d.App).ReadTx(context.Background(), biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select distance_m, outside_radius from staff_attendance_events where id = $1`, id).Scan(&distance, &outside)
	})
	if err != nil {
		t.Fatal(err)
	}
	return distance, outside
}

func attPtr[T any](v T) *T { return &v }

func TestAttendanceRadiusIsFlaggedNotRefused(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	scope := auth.ScopeAll()

	// No outlet coordinates yet: a distance the tablet sends is ignored, the row is "not checked".
	id0 := uuid.New()
	want(t, r.clockAt(t, r.a, r.a.cashier, api.KindClockIn, id0, r.at(8, 0), attPtr(5000)), syncapi.Applied, "")
	if d, o := r.rowOf(t, r.a.biz, id0); d != nil || o != nil {
		t.Fatalf("no outlet coordinates, yet distance %v outside %v", d, o)
	}

	if _, err := r.svc.SetLocation(ctx, r.a.biz, scope, r.a.outlet, attPtr(-6.2), nil); err == nil {
		t.Error("latitude without longitude was accepted")
	}
	if _, err := r.svc.SetLocation(ctx, r.a.biz, scope, r.a.outlet, attPtr(91.0), attPtr(106.8)); err == nil {
		t.Error("latitude 91 was accepted")
	}
	loc, err := r.svc.SetLocation(ctx, r.a.biz, scope, r.a.outlet, attPtr(-6.2), attPtr(106.8))
	if err != nil || loc.Latitude == nil || *loc.Latitude != -6.2 {
		t.Fatalf("set location: %+v %v", loc, err)
	}
	// An outlet of the other business is not found (RLS), one outside the caller's scope is 403.
	if _, err := r.svc.SetLocation(ctx, r.a.biz, scope, r.b.outlet, attPtr(1.0), attPtr(1.0)); err == nil {
		t.Error("an outlet of another business was written")
	}
	if _, err := r.svc.SetLocation(ctx, r.a.biz, auth.ScopeOf([]uuid.UUID{r.a.otherOutlet}), r.a.outlet, attPtr(1.0), attPtr(1.0)); err == nil {
		t.Error("an outlet outside the scope was written")
	}

	// Default radius 100: exactly at the limit is inside, one metre more is outside, no location is not checked.
	cases := []struct {
		name    string
		dist    *int
		checked bool
		outside bool
	}{
		{"at the limit", attPtr(100), true, false},
		{"one metre beyond", attPtr(101), true, true},
		{"on the spot", attPtr(0), true, false},
		{"no location sent", nil, false, false},
	}
	ids := map[string]uuid.UUID{}
	for i, c := range cases {
		id := uuid.New()
		ids[c.name] = id
		kind := api.KindClockOut
		if i%2 == 1 {
			kind = api.KindClockIn
		}
		want(t, r.clockAt(t, r.a, r.a.cashier, kind, id, r.at(9, i), c.dist), syncapi.Applied, "")
		d, o := r.rowOf(t, r.a.biz, id)
		if c.checked != (d != nil && o != nil) {
			t.Fatalf("%s: checked=%v, row has %v/%v", c.name, c.checked, d, o)
		}
		if c.checked && (*d != *c.dist || *o != c.outside) {
			t.Errorf("%s: distance %d outside %v", c.name, *d, *o)
		}
	}
	want(t, r.clockAt(t, r.a, r.a.cashier, api.KindClockIn, uuid.New(), r.at(10, 0), attPtr(-1)), syncapi.Rejected, api.RejectInvalidPayload)

	// A resend of the same event does not change the first answer.
	want(t, r.clockAt(t, r.a, r.a.cashier, api.KindClockIn, ids["one metre beyond"], r.at(9, 1), attPtr(1)), syncapi.Applied, "")
	if _, o := r.rowOf(t, r.a.biz, ids["one metre beyond"]); o == nil || !*o {
		t.Error("a resend rewrote the first reading")
	}

	// A wider radius applies to later readings only; the limits are 20 and 300.
	for _, bad := range []int{19, 301} {
		if _, err := r.svc.UpdateSettings(ctx, r.a.biz, api.SettingsPatch{RadiusM: attPtr(bad)}); err == nil {
			t.Errorf("radius %d was accepted", bad)
		}
	}
	if s, err := r.svc.UpdateSettings(ctx, r.a.biz, api.SettingsPatch{RadiusM: attPtr(300)}); err != nil || s.RadiusM != 300 {
		t.Fatalf("radius 300: %+v %v", s, err)
	}

	// The day list and the recap carry the figures.
	day, err := r.svc.Day(ctx, r.a.biz, r.date(), nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, it := range day.Items {
		for _, e := range it.Events {
			if e.ID == ids["one metre beyond"] && e.DistanceM != nil && *e.DistanceM == 101 && e.OutsideRadius != nil && *e.OutsideRadius {
				seen++
			}
		}
	}
	if seen != 1 {
		t.Errorf("the day list did not show the reading outside the radius")
	}
	rec := r.recap(t, r.a.biz, r.a.cashier)
	if rec.OutsideRadiusCount != 1 || rec.MaxDistanceM == nil || *rec.MaxDistanceM != 101 {
		t.Errorf("recap outside=%d max=%v, want 1 and 101", rec.OutsideRadiusCount, rec.MaxDistanceM)
	}
	f, err := r.svc.Export(ctx, r.a.biz, r.date(), r.date(), "csv", nil)
	if err != nil || !strings.Contains(string(f.Data), "Di luar radius (kali)") {
		t.Errorf("export lacks the location columns: %v", err)
	}

	// The tablet gets the coordinates and the radius of its own outlet, and none of another business.
	err = tenant.New(r.d.App).ReadTx(ctx, r.a.biz, func(ctx context.Context, tx pgx.Tx) error {
		out, err := attendance.SettingsReader().Read(ctx, tx, r.a.dev(), []uuid.UUID{r.a.biz})
		if err != nil {
			return err
		}
		var m map[string]any
		_ = json.Unmarshal(out[r.a.biz], &m)
		if m["radius_m"] != float64(300) || m["outlet_latitude"] != -6.2 || m["outlet_longitude"] != 106.8 {
			t.Errorf("settings entity: %v", m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from change_log where entity = 'staff_attendance_settings' and entity_id = $1`, r.a.biz); n < 2 {
		t.Errorf("a location change told no device (%d change_log rows)", n)
	}

	// Clearing the coordinates stops the check.
	if _, err := r.svc.SetLocation(ctx, r.a.biz, scope, r.a.outlet, nil, nil); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	want(t, r.clockAt(t, r.a, r.a.cashier, api.KindClockOut, id, r.at(11, 0), attPtr(9999)), syncapi.Applied, "")
	if d, _ := r.rowOf(t, r.a.biz, id); d != nil {
		t.Error("a cleared location was still checked")
	}
	if _, err := r.svc.Locations(ctx, r.b.biz, nil); err == nil {
		t.Error("locations were served with the module off")
	}
}

func TestAttendanceOvertimeInRecap(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	r.schedule(t, r.a, "08:00", "16:00")
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockIn, uuid.New(), r.at(8, 0)), syncapi.Applied, "")
	want(t, r.clock(t, r.a, r.a.cashier, api.KindClockOut, uuid.New(), r.at(17, 30)), syncapi.Applied, "")
	if row := r.recap(t, r.a.biz, r.a.cashier); row.OvertimeMin != 90 {
		t.Errorf("overtime %d min, want 90", row.OvertimeMin)
	}
	day, err := r.svc.Day(context.Background(), r.a.biz, r.date(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range day.Items {
		if it.Staff.ID == r.a.cashier && it.OvertimeMin != 90 {
			t.Errorf("day overtime %d, want 90", it.OvertimeMin)
		}
	}
}

func TestAttendanceBulkScheduleTenStaffIdempotent(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	var staff []uuid.UUID
	for i := 0; i < 10; i++ {
		id := uuid.New()
		r.exec(t, r.a.biz, `insert into memberships (id, business_id, display_name, role, all_outlets, status) values ($1, $2, $3, 'cashier', true, 'active')`,
			id, r.a.biz, "Massal "+string(rune('A'+i)))
		staff = append(staff, id)
	}
	// Mon..Fri of the week after next, so no day has passed.
	m := mondayOf(time.Now().In(wib).AddDate(0, 0, 14))
	in := api.BulkSchedule{
		StaffIDs: staff, From: m.Format("2006-01-02"), To: m.AddDate(0, 0, 6).Format("2006-01-02"),
		Weekdays: []int{1, 2, 3, 4, 5}, Shift: api.Shift{Start: "09:00", End: "17:00"},
	}
	res, err := r.svc.BulkSchedule(ctx, r.a.biz, in, nil)
	if err != nil || res.Created != 50 || res.Updated != 0 || res.Unchanged != 0 {
		t.Fatalf("first apply: %+v %v", res, err)
	}
	res, err = r.svc.BulkSchedule(ctx, r.a.biz, in, nil)
	if err != nil || res.Created != 0 || res.Updated != 0 || res.Unchanged != 50 {
		t.Fatalf("second apply must change nothing: %+v %v", res, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from staff_attendance_schedules where business_id = $1 and membership_id = any($2)`, r.a.biz, staff); n != 50 {
		t.Fatalf("%d shifts stored, want 50", n)
	}
	// A different shift replaces the old one on the same days (and only those).
	in.Weekdays, in.Shift = []int{1, 2}, api.Shift{Start: "10:00", End: "18:00"}
	res, err = r.svc.BulkSchedule(ctx, r.a.biz, in, nil)
	if err != nil || res.Updated != 20 || res.Created != 0 {
		t.Fatalf("replace: %+v %v", res, err)
	}
	if n := r.count(t, r.a.biz, `select count(*) from staff_attendance_schedules where business_id = $1 and start_time = '10:00' and membership_id = any($2)`, r.a.biz, staff); n != 20 {
		t.Fatalf("%d shifts at 10:00, want 20", n)
	}

	bad := map[string]func(api.BulkSchedule) api.BulkSchedule{
		"past": func(b api.BulkSchedule) api.BulkSchedule {
			b.From = time.Now().In(wib).AddDate(0, 0, -2).Format("2006-01-02")
			return b
		},
		"other staff": func(b api.BulkSchedule) api.BulkSchedule { b.StaffIDs = []uuid.UUID{r.a.other}; return b },
		"no staff":    func(b api.BulkSchedule) api.BulkSchedule { b.StaffIDs = nil; return b },
		"no weekdays": func(b api.BulkSchedule) api.BulkSchedule { b.Weekdays = nil; return b },
		"weekday 8":   func(b api.BulkSchedule) api.BulkSchedule { b.Weekdays = []int{8}; return b },
		"same times":  func(b api.BulkSchedule) api.BulkSchedule { b.Shift = api.Shift{Start: "09:00", End: "09:00"}; return b },
		"too long":    func(b api.BulkSchedule) api.BulkSchedule { b.To = m.AddDate(0, 0, 200).Format("2006-01-02"); return b },
	}
	for name, f := range bad {
		if _, err := r.svc.BulkSchedule(ctx, r.a.biz, f(in), nil); err == nil {
			t.Errorf("bulk %q was accepted", name)
		}
	}
	wantProblem(t, func() error { _, err := r.svc.BulkSchedule(ctx, r.a.biz, bad["past"](in), nil); return err }(), "schedule_in_past")
	wantProblem(t, func() error { _, err := r.svc.BulkSchedule(ctx, r.a.biz, bad["other staff"](in), nil); return err }(), "unknown_staff")
	// Staff who work only at the other outlet are unknown to a caller limited to this one, and known to one limited to theirs.
	local := in
	local.StaffIDs = []uuid.UUID{r.a.elsewhere}
	wantProblem(t, func() error { _, err := r.svc.BulkSchedule(ctx, r.a.biz, local, []uuid.UUID{r.a.outlet}); return err }(), "unknown_staff")
	if res, err := r.svc.BulkSchedule(ctx, r.a.biz, local, []uuid.UUID{r.a.otherOutlet}); err != nil || res.Created != 2 {
		t.Errorf("scoped caller: %+v %v", res, err)
	}
	if _, err := r.svc.BulkSchedule(ctx, r.b.biz, in, nil); err == nil {
		t.Error("bulk schedule served with the module off")
	}
}

func TestAttendanceLocationsIsolation(t *testing.T) {
	r := newAttendanceRig(t)
	r.enable(t, r.a.biz)
	ctx := context.Background()
	if _, err := r.svc.SetLocation(ctx, r.a.biz, auth.ScopeAll(), r.a.outlet, attPtr(-6.2), attPtr(106.8)); err != nil {
		t.Fatal(err)
	}
	err := tenant.New(r.d.App).ReadTx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from staff_attendance_locations where business_id = $1`, r.a.biz).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("business b read %d locations of business a", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = tenant.New(r.d.App).Tx(ctx, r.b.biz, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into staff_attendance_locations (business_id, outlet_id, latitude, longitude) values ($1, $2, 1, 1)`, r.a.biz, r.a.outlet)
		return err
	})
	if err == nil {
		t.Error("business b wrote a location into business a")
	}
	// The location list shows both outlets of business a, with coordinates only where set.
	list, err := r.svc.Locations(ctx, r.a.biz, nil)
	if err != nil || len(list) < 1 {
		t.Fatalf("locations: %v %v", list, err)
	}
	for _, l := range list {
		if (l.OutletID == r.a.outlet) != (l.Latitude != nil) {
			t.Errorf("outlet %s coordinates %v", l.OutletID, l.Latitude)
		}
	}
	_ = platform.Business{}
}
