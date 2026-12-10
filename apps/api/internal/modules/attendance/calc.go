package attendance

// The attendance rules as pure functions: clock events in, sessions and day judgements out. No
// database, no clock of its own, so the recap math is testable with a table (docs/specs/modules/
// staff-attendance.md, "Aturan"). Wages and taxes are not computed here or anywhere in the module.

import (
	"sort"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/modules/attendance/api"
)

// maxSession is how long a clock-in may stay open. A clock-in older than this that was never closed is
// a forgotten clock-out ("perlu dikoreksi"), and the next clock-in starts a new session instead of
// being swallowed as a double tap.
const maxSession = 16 * time.Hour

const dateLayout = "2006-01-02"

// event is one effective clock event: not voided and not replaced by a correction.
type event struct {
	ID         uuid.UUID
	Membership uuid.UUID
	Kind       string
	At         time.Time
}

func kindRank(k string) int {
	switch k {
	case api.KindClockIn:
		return 0
	case api.KindBreakStart:
		return 1
	case api.KindBreakEnd:
		return 2
	}
	return 3
}

// session is one stay at work: clock-in to clock-out, minus breaks.
type session struct {
	in, out    time.Time
	breakMin   int
	breakStart time.Time // set while a break is running
	missingIn  bool      // a clock-out with no clock-in before it
	missingOut bool      // a clock-in that was never closed and is older than maxSession
	ongoing    bool      // a clock-in not closed yet, still within maxSession
}

func (s session) closed() bool { return !s.in.IsZero() && !s.out.IsZero() }

func (s session) workedMin() int {
	if !s.closed() {
		return 0
	}
	m := int(s.out.Sub(s.in)/time.Minute) - s.breakMin
	if m < 0 {
		return 0
	}
	return m
}

// pair turns the events of one staff member into sessions. Rules: the first clock-in wins over a
// double tap; a clock-out with no open session is kept as its own row (missingIn); an open session
// older than maxSession is closed as missingOut when the next event arrives or when now passes it;
// a break outside a session is ignored; an open break ends at the clock-out.
func pair(evs []event, now time.Time) []session {
	evs = append([]event(nil), evs...)
	sort.SliceStable(evs, func(i, j int) bool {
		if !evs[i].At.Equal(evs[j].At) {
			return evs[i].At.Before(evs[j].At)
		}
		if ri, rj := kindRank(evs[i].Kind), kindRank(evs[j].Kind); ri != rj {
			return ri < rj
		}
		return evs[i].ID.String() < evs[j].ID.String()
	})
	var out []session
	var cur *session
	closeBreak := func(at time.Time) {
		if cur != nil && !cur.breakStart.IsZero() {
			if at.After(cur.breakStart) {
				cur.breakMin += int(at.Sub(cur.breakStart) / time.Minute)
			}
			cur.breakStart = time.Time{}
		}
	}
	for _, e := range evs {
		if cur != nil && e.At.Sub(cur.in) > maxSession {
			cur.missingOut, cur.breakStart = true, time.Time{}
			out, cur = append(out, *cur), nil
		}
		switch e.Kind {
		case api.KindClockIn:
			if cur == nil {
				cur = &session{in: e.At}
			}
		case api.KindClockOut:
			if cur == nil {
				out = append(out, session{out: e.At, missingIn: true})
				continue
			}
			closeBreak(e.At)
			cur.out = e.At
			out, cur = append(out, *cur), nil
		case api.KindBreakStart:
			if cur != nil && cur.breakStart.IsZero() {
				cur.breakStart = e.At
			}
		case api.KindBreakEnd:
			closeBreak(e.At)
		}
	}
	if cur != nil {
		if now.Sub(cur.in) > maxSession {
			cur.missingOut, cur.breakStart = true, time.Time{}
		} else {
			cur.ongoing = true
		}
		out = append(out, *cur)
	}
	return out
}

// sessionDate is the local day a session counts for: the day of the clock-in (the day of the clock-out
// when there is no clock-in).
func sessionDate(s session, loc *time.Location) string {
	if s.in.IsZero() {
		return s.out.In(loc).Format(dateLayout)
	}
	return s.in.In(loc).Format(dateLayout)
}

// groupDays groups sessions by local day, in time order.
func groupDays(ss []session, loc *time.Location) map[string][]session {
	out := map[string][]session{}
	for _, s := range ss {
		d := sessionDate(s, loc)
		out[d] = append(out[d], s)
	}
	return out
}

// atLocal is a "HH:MM" wall time on a local date, as an instant.
func atLocal(date, hhmm string, loc *time.Location) (time.Time, bool) {
	t, err := time.ParseInLocation(dateLayout+" 15:04", date+" "+hhmm, loc)
	return t, err == nil
}

// shiftSpan is the instants a schedule covers on a date; an end that is not after the start means the
// next day.
func shiftSpan(date string, sch api.Shift, loc *time.Location) (start, end time.Time, ok bool) {
	start, ok1 := atLocal(date, sch.Start, loc)
	end, ok2 := atLocal(date, sch.End, loc)
	if !ok1 || !ok2 {
		return time.Time{}, time.Time{}, false
	}
	if !end.After(start) {
		end = end.AddDate(0, 0, 1)
	}
	return start, end, true
}

// judgement is what one day of one staff member comes to.
type judgement struct {
	Present   bool
	Ongoing   bool
	OnBreak   bool
	FirstIn   time.Time
	LastOut   time.Time
	WorkedMin int
	LateMin   int
	Late      bool
	EarlyMin  int
	Early     bool
	NeedsFix  bool // a clock-in never closed, or a clock-out with no clock-in
	// OvertimeMin: minutes worked above the scheduled duration of the day; 0 without a schedule. A night shift
	// is judged on its own start day (the session day), so crossing midnight changes nothing.
	OvertimeMin int
	Absent      bool
	Scheduled   bool
}

// judge applies the schedule and the tolerance to the sessions of one local day. today is the local
// date of now: a scheduled day is absent only once it is over (date before today).
func judge(date string, ss []session, sch *api.Shift, tol api.Settings, loc *time.Location, today string) judgement {
	j := judgement{Scheduled: sch != nil}
	sorted := append([]session(nil), ss...)
	sort.SliceStable(sorted, func(a, b int) bool {
		ta, tb := sorted[a].in, sorted[b].in
		if ta.IsZero() {
			ta = sorted[a].out
		}
		if tb.IsZero() {
			tb = sorted[b].out
		}
		return ta.Before(tb)
	})
	for _, s := range sorted {
		j.WorkedMin += s.workedMin()
		if s.missingIn || s.missingOut {
			j.NeedsFix = true
		}
		if s.in.IsZero() {
			continue
		}
		j.Present = true
		if j.FirstIn.IsZero() {
			j.FirstIn = s.in
		}
		if s.ongoing {
			j.Ongoing = true
			j.OnBreak = !s.breakStart.IsZero()
		}
		if s.closed() {
			j.LastOut = s.out
		}
	}
	if sch != nil {
		if start, end, ok := shiftSpan(date, *sch, loc); ok {
			if over := j.WorkedMin - int(end.Sub(start)/time.Minute); over > 0 {
				j.OvertimeMin = over
			}
			if !j.FirstIn.IsZero() && j.FirstIn.After(start) {
				j.LateMin = int(j.FirstIn.Sub(start) / time.Minute)
				j.Late = j.LateMin > tol.LateToleranceMin
			}
			// An early leave is judged on the last session only when it is closed.
			if n := len(sorted); n > 0 && sorted[n-1].closed() && end.After(j.LastOut) {
				j.EarlyMin = int(end.Sub(j.LastOut) / time.Minute)
				j.Early = j.EarlyMin > tol.EarlyToleranceMin
			}
		}
		j.Absent = !j.Present && date < today
	}
	return j
}

// recapTotals adds days up for the payroll recap.
type recapTotals struct {
	ScheduledDays int
	DaysPresent   int
	AbsentDays    int
	WorkedMin     int
	LateCount     int
	LateMin       int
	EarlyCount    int
	EarlyMin      int
	NeedsFixDays  int
	OvertimeMin   int
}

func (t *recapTotals) add(j judgement) {
	if j.Scheduled {
		t.ScheduledDays++
	}
	if j.Present {
		t.DaysPresent++
	}
	if j.Absent {
		t.AbsentDays++
	}
	t.WorkedMin += j.WorkedMin
	t.OvertimeMin += j.OvertimeMin
	if j.Late {
		t.LateCount++
		t.LateMin += j.LateMin
	}
	if j.Early {
		t.EarlyCount++
		t.EarlyMin += j.EarlyMin
	}
	if j.NeedsFix {
		t.NeedsFixDays++
	}
}

// dates lists the local dates from..to, both included.
func dates(from, to string) []string {
	a, err1 := time.Parse(dateLayout, from)
	b, err2 := time.Parse(dateLayout, to)
	if err1 != nil || err2 != nil {
		return nil
	}
	var out []string
	for d := a; !d.After(b); d = d.AddDate(0, 0, 1) {
		out = append(out, d.Format(dateLayout))
	}
	return out
}
