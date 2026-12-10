package attendance

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/modules/attendance/api"
)

var jkt = time.FixedZone("WIB", 7*3600)

// at is a local (WIB) time on 2026-12-07 plus a day offset.
func at(day int, hh, mm int) time.Time {
	return time.Date(2026, 12, 7+day, hh, mm, 0, 0, jkt).UTC()
}

func ev(kind string, t time.Time) event {
	return event{ID: uuid.New(), Membership: uuid.Nil, Kind: kind, At: t}
}

var tol = api.Settings{LateToleranceMin: 10, EarlyToleranceMin: 10}

func TestPairBasicDayWithBreak(t *testing.T) {
	ss := pair([]event{
		ev(api.KindClockOut, at(0, 17, 0)),
		ev(api.KindClockIn, at(0, 8, 0)),
		ev(api.KindBreakStart, at(0, 12, 0)),
		ev(api.KindBreakEnd, at(0, 12, 30)),
	}, at(1, 0, 0))
	if len(ss) != 1 || !ss[0].closed() {
		t.Fatalf("want one closed session, got %+v", ss)
	}
	if got := ss[0].workedMin(); got != 9*60-30 {
		t.Fatalf("worked %d min, want %d", got, 9*60-30)
	}
}

func TestPairDoubleTapKeepsFirst(t *testing.T) {
	ss := pair([]event{
		ev(api.KindClockIn, at(0, 8, 0)),
		ev(api.KindClockIn, at(0, 8, 1)),
		ev(api.KindClockOut, at(0, 16, 0)),
	}, at(1, 0, 0))
	if len(ss) != 1 || !ss[0].in.Equal(at(0, 8, 0)) || ss[0].workedMin() != 480 {
		t.Fatalf("got %+v", ss)
	}
}

func TestPairForgottenClockOutDoesNotSwallowNextDay(t *testing.T) {
	ss := pair([]event{
		ev(api.KindClockIn, at(0, 8, 0)), // never closed
		ev(api.KindClockIn, at(1, 8, 0)),
		ev(api.KindClockOut, at(1, 16, 0)),
	}, at(2, 0, 0))
	if len(ss) != 2 || !ss[0].missingOut || ss[0].workedMin() != 0 || ss[1].workedMin() != 480 {
		t.Fatalf("got %+v", ss)
	}
}

func TestPairOrphanClockOut(t *testing.T) {
	ss := pair([]event{ev(api.KindClockOut, at(0, 16, 0))}, at(1, 0, 0))
	if len(ss) != 1 || !ss[0].missingIn || ss[0].workedMin() != 0 {
		t.Fatalf("got %+v", ss)
	}
}

func TestPairOngoingIsNotMissingOut(t *testing.T) {
	ss := pair([]event{ev(api.KindClockIn, at(0, 8, 0)), ev(api.KindBreakStart, at(0, 12, 0))}, at(0, 12, 10))
	if len(ss) != 1 || !ss[0].ongoing || ss[0].missingOut || ss[0].breakStart.IsZero() {
		t.Fatalf("got %+v", ss)
	}
	// Past maxSession with no clock-out: forgotten.
	ss = pair([]event{ev(api.KindClockIn, at(0, 8, 0))}, at(1, 8, 0))
	if len(ss) != 1 || ss[0].ongoing || !ss[0].missingOut {
		t.Fatalf("got %+v", ss)
	}
}

func TestPairOpenBreakEndsAtClockOut(t *testing.T) {
	ss := pair([]event{
		ev(api.KindClockIn, at(0, 8, 0)), ev(api.KindBreakStart, at(0, 15, 0)), ev(api.KindClockOut, at(0, 16, 0)),
	}, at(1, 0, 0))
	if ss[0].breakMin != 60 || ss[0].workedMin() != 7*60 {
		t.Fatalf("got %+v", ss[0])
	}
}

func TestJudgeLateAndEarlyWithTolerance(t *testing.T) {
	sch := &api.Shift{Start: "08:00", End: "16:00"}
	day := "2026-12-07"
	cases := []struct {
		name       string
		in, out    time.Time
		late, earl bool
		lateMin    int
		earlMin    int
	}{
		{"on time", at(0, 7, 55), at(0, 16, 2), false, false, 0, 0},
		{"inside tolerance", at(0, 8, 10), at(0, 15, 50), false, false, 10, 10},
		{"late", at(0, 8, 11), at(0, 16, 0), true, false, 11, 0},
		{"early leave", at(0, 8, 0), at(0, 15, 30), false, true, 0, 30},
		{"both", at(0, 9, 0), at(0, 14, 0), true, true, 60, 120},
	}
	for _, c := range cases {
		ss := pair([]event{ev(api.KindClockIn, c.in), ev(api.KindClockOut, c.out)}, at(1, 0, 0))
		j := judge(day, groupDays(ss, jkt)[day], sch, tol, jkt, "2026-12-08")
		if j.Late != c.late || j.Early != c.earl || j.LateMin != c.lateMin || j.EarlyMin != c.earlMin || !j.Present {
			t.Errorf("%s: got late=%v(%d) early=%v(%d)", c.name, j.Late, j.LateMin, j.Early, j.EarlyMin)
		}
	}
}

func TestJudgeOvernightShift(t *testing.T) {
	sch := &api.Shift{Start: "22:00", End: "06:00"}
	day := "2026-12-07"
	ss := pair([]event{ev(api.KindClockIn, at(0, 22, 3)), ev(api.KindClockOut, at(1, 5, 59))}, at(2, 0, 0))
	groups := groupDays(ss, jkt)
	if len(groups[day]) != 1 || len(groups["2026-12-08"]) != 0 {
		t.Fatalf("a night shift counts for the day it started: %+v", groups)
	}
	j := judge(day, groups[day], sch, tol, jkt, "2026-12-09")
	if j.Late || j.Early || j.WorkedMin != 7*60+56 {
		t.Fatalf("got %+v", j)
	}
}

func TestJudgeAbsentAndUnscheduled(t *testing.T) {
	sch := &api.Shift{Start: "08:00", End: "16:00"}
	if j := judge("2026-12-07", nil, sch, tol, jkt, "2026-12-08"); !j.Absent || j.Present {
		t.Fatalf("scheduled past day with no clock-in is absent: %+v", j)
	}
	if j := judge("2026-12-08", nil, sch, tol, jkt, "2026-12-08"); j.Absent {
		t.Fatalf("today is not over yet: %+v", j)
	}
	ss := pair([]event{ev(api.KindClockIn, at(0, 9, 0)), ev(api.KindClockOut, at(0, 12, 0))}, at(1, 0, 0))
	j := judge("2026-12-07", groupDays(ss, jkt)["2026-12-07"], nil, tol, jkt, "2026-12-08")
	if j.Late || j.Early || j.Absent || !j.Present || j.WorkedMin != 180 {
		t.Fatalf("no schedule, no flags: %+v", j)
	}
}

func TestRecapTotals(t *testing.T) {
	sch := &api.Shift{Start: "08:00", End: "16:00"}
	events := []event{
		// Mon 7: 08:15-16:00 late 15
		ev(api.KindClockIn, at(0, 8, 15)), ev(api.KindClockOut, at(0, 16, 0)),
		// Tue 8: absent (scheduled, nothing)
		// Wed 9: 08:00-15:00 early 60, with a 30 min break
		ev(api.KindClockIn, at(2, 8, 0)), ev(api.KindBreakStart, at(2, 12, 0)), ev(api.KindBreakEnd, at(2, 12, 30)), ev(api.KindClockOut, at(2, 15, 0)),
		// Thu 10: clock-in never closed
		ev(api.KindClockIn, at(3, 8, 0)),
	}
	groups := groupDays(pair(events, at(5, 0, 0)), jkt)
	var tot recapTotals
	for _, d := range dates("2026-12-07", "2026-12-10") {
		tot.add(judge(d, groups[d], sch, tol, jkt, "2026-12-11"))
	}
	want := recapTotals{ScheduledDays: 4, DaysPresent: 3, AbsentDays: 1, WorkedMin: 465 + 390, LateCount: 1, LateMin: 15, EarlyCount: 1, EarlyMin: 60, NeedsFixDays: 1}
	if tot != want {
		t.Fatalf("got %+v\nwant %+v", tot, want)
	}
}

func TestJudgeOvertime(t *testing.T) {
	day := "2026-12-07"
	day8 := &api.Shift{Start: "08:00", End: "16:00"}
	cases := []struct {
		name string
		sch  *api.Shift
		in   time.Time
		out  time.Time
		want int
	}{
		{"exactly the scheduled hours", day8, at(0, 8, 0), at(0, 16, 0), 0},
		{"90 minutes past the end", day8, at(0, 8, 0), at(0, 17, 30), 90},
		{"shorter than scheduled", day8, at(0, 8, 0), at(0, 15, 0), 0},
		{"no schedule, no overtime", nil, at(0, 8, 0), at(0, 20, 0), 0},
		{"night shift worked past the end across midnight", &api.Shift{Start: "22:00", End: "06:00"}, at(0, 22, 0), at(1, 7, 15), 75},
		{"night shift on time", &api.Shift{Start: "22:00", End: "06:00"}, at(0, 22, 0), at(1, 6, 0), 0},
	}
	for _, c := range cases {
		ss := pair([]event{ev(api.KindClockIn, c.in), ev(api.KindClockOut, c.out)}, at(3, 0, 0))
		j := judge(day, groupDays(ss, jkt)[day], c.sch, tol, jkt, "2026-12-10")
		if j.OvertimeMin != c.want {
			t.Errorf("%s: overtime %d, want %d", c.name, j.OvertimeMin, c.want)
		}
	}
	// A session that never closed has no worked minutes, so no overtime.
	ss := pair([]event{ev(api.KindClockIn, at(0, 8, 0))}, at(0, 23, 0))
	if j := judge(day, groupDays(ss, jkt)[day], day8, tol, jkt, "2026-12-10"); j.OvertimeMin != 0 {
		t.Errorf("open session overtime %d", j.OvertimeMin)
	}
	var tot recapTotals
	for _, m := range []int{30, 0, 45} {
		tot.add(judgement{OvertimeMin: m})
	}
	if tot.OvertimeMin != 75 {
		t.Errorf("recap overtime %d, want 75", tot.OvertimeMin)
	}
}
