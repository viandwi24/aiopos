package attendance

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/attendance/api"
	"pos/api/internal/modules/attendance/store"
	"pos/api/internal/platform/tenant"
)

// period is everything the day list and the recap are computed from.
type period struct {
	loc      *time.Location
	settings api.Settings
	staff    []api.Staff
	raw      map[uuid.UUID][]store.ListEventsRow
	sched    map[uuid.UUID]map[string]api.Shift
}

// loadPeriod reads the staff, the clock rows and the shifts of the local dates from..to. The clock rows come
// from a day before to a day after, so a session that crosses midnight is whole.
func loadPeriod(ctx context.Context, q *store.Queries, businessID uuid.UUID, outlets []uuid.UUID, from, to time.Time, loc *time.Location) (period, error) {
	p := period{loc: loc, raw: map[uuid.UUID][]store.ListEventsRow{}, sched: map[uuid.UUID]map[string]api.Shift{}}
	var err error
	if p.settings, err = loadSettings(ctx, q, businessID); err != nil {
		return p, err
	}
	start, end := localStart(from, loc), localStart(to.AddDate(0, 0, 1), loc)
	if p.staff, err = staffOf(ctx, q, businessID, outlets, start, end); err != nil {
		return p, err
	}
	if len(p.staff) == 0 {
		return p, nil
	}
	ids := staffIDs(p.staff)
	rows, err := q.ListEvents(ctx, store.ListEventsParams{
		BusinessID: businessID, FromAt: start.AddDate(0, 0, -1), ToAt: end.AddDate(0, 0, 1), Ids: ids,
	})
	if err != nil {
		return p, fmt.Errorf("attendance events: %w", err)
	}
	for _, r := range rows {
		p.raw[r.MembershipID] = append(p.raw[r.MembershipID], r)
	}
	sch, err := q.ListSchedules(ctx, store.ListSchedulesParams{BusinessID: businessID, FromDate: from, ToDate: to})
	if err != nil {
		return p, fmt.Errorf("attendance schedules: %w", err)
	}
	for _, r := range sch {
		if p.sched[r.MembershipID] == nil {
			p.sched[r.MembershipID] = map[string]api.Shift{}
		}
		p.sched[r.MembershipID][r.WorkDate.Format(dateLayout)] = api.Shift{Start: r.StartTime, End: r.EndTime}
	}
	return p, nil
}

// effective is what counts: rows that are neither voided nor replaced by a correction.
func effective(rows []store.ListEventsRow) []event {
	out := make([]event, 0, len(rows))
	for _, r := range rows {
		if !r.Voided && !r.Superseded {
			out = append(out, event{ID: r.ID, Membership: r.MembershipID, Kind: r.Kind, At: r.EffectiveAt})
		}
	}
	return out
}

func (p period) shiftOf(id uuid.UUID, date string) *api.Shift {
	if sh, ok := p.sched[id][date]; ok {
		return &sh
	}
	return nil
}

func toEvent(r store.ListEventsRow) api.Event {
	e := api.Event{
		ID: r.ID, OutletID: r.OutletID, Kind: r.Kind, DeviceTime: r.DeviceTime.UTC(), ReceivedAt: r.ReceivedAt.UTC(),
		EffectiveAt: r.EffectiveAt.UTC(), Source: r.Source, Voided: r.Voided, Superseded: r.Superseded,
		Reason: r.Reason, CreatedByName: r.CreatedByName, Flag: r.Flag, DeviceName: r.DeviceName,
	}
	if r.DistanceM.Valid {
		d := int(r.DistanceM.Int32)
		e.DistanceM = &d
	}
	if r.OutsideRadius.Valid {
		o := r.OutsideRadius.Bool
		e.OutsideRadius = &o
	}
	if r.DeviceID.Valid {
		id := r.DeviceID.UUID
		e.DeviceID = &id
	}
	if r.CorrectsID.Valid {
		id := r.CorrectsID.UUID
		e.CorrectsID = &id
	}
	return e
}

func utcPtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// Day implements api.Service.
func (s *Service) Day(ctx context.Context, businessID uuid.UUID, date string, outlets []uuid.UUID) (api.Day, error) {
	d, err := parseDate(date)
	if err != nil {
		return api.Day{}, err
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Day
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		loc, tz, err := s.begin(ctx, tx)
		if err != nil {
			return err
		}
		p, err := loadPeriod(ctx, store.New(tx), businessID, outlets, d, d, loc)
		if err != nil {
			return err
		}
		now := s.now().UTC()
		today := now.In(loc).Format(dateLayout)
		dayFrom, dayTo := localStart(d, loc), localStart(d.AddDate(0, 0, 1), loc)
		out = api.Day{Date: date, Timezone: tz, Settings: p.settings, Items: make([]api.DayRow, 0, len(p.staff))}
		for _, st := range p.staff {
			sessions := groupDays(pair(effective(p.raw[st.ID]), now), loc)[date]
			sh := p.shiftOf(st.ID, date)
			j := judge(date, sessions, sh, p.settings, loc, today)
			row := api.DayRow{
				Staff: st, Shift: sh, State: dayState(j), FirstIn: utcPtr(j.FirstIn), LastOut: utcPtr(j.LastOut),
				WorkedMin: j.WorkedMin, LateMin: j.LateMin, Late: j.Late, EarlyMin: j.EarlyMin, Early: j.Early,
				NeedsFix: j.NeedsFix, OvertimeMin: j.OvertimeMin, Events: []api.Event{},
			}
			for _, r := range p.raw[st.ID] {
				if !r.EffectiveAt.Before(dayFrom) && r.EffectiveAt.Before(dayTo) {
					row.Events = append(row.Events, toEvent(r))
				}
			}
			out.Items = append(out.Items, row)
		}
		return nil
	})
	return out, err
}

// locationTotals counts the rows of the period that counted (not voided, not replaced) and were received beyond
// the radius, and the largest distance a tablet measured (nil when none was checked).
func locationTotals(rows []store.ListEventsRow, from, to time.Time) (outside int, max *int) {
	for _, r := range rows {
		if r.Voided || r.Superseded || r.EffectiveAt.Before(from) || !r.EffectiveAt.Before(to) || !r.DistanceM.Valid {
			continue
		}
		if r.OutsideRadius.Valid && r.OutsideRadius.Bool {
			outside++
		}
		if d := int(r.DistanceM.Int32); max == nil || d > *max {
			v := d
			max = &v
		}
	}
	return outside, max
}

func dayState(j judgement) string {
	switch {
	case j.Ongoing && j.OnBreak:
		return "on_break"
	case j.Ongoing:
		return "ongoing"
	case j.Present:
		return "present"
	case j.Absent:
		return "absent"
	case j.Scheduled:
		return "scheduled"
	}
	return "off"
}

// Recap implements api.Service.
func (s *Service) Recap(ctx context.Context, businessID uuid.UUID, from, to string, outlets []uuid.UUID) (api.Recap, error) {
	a, err := parseDate(from)
	if err != nil {
		return api.Recap{}, err
	}
	b, err := parseDate(to)
	if err != nil {
		return api.Recap{}, err
	}
	if b.Before(a) {
		return api.Recap{}, badRequest("Tanggal akhir sebelum tanggal awal.")
	}
	if int(b.Sub(a)/(24*time.Hour))+1 > api.MaxRangeDays {
		return api.Recap{}, badRequest("Rekap paling lama %d hari.", api.MaxRangeDays)
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Recap
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		loc, tz, err := s.begin(ctx, tx)
		if err != nil {
			return err
		}
		p, err := loadPeriod(ctx, store.New(tx), businessID, outlets, a, b, loc)
		if err != nil {
			return err
		}
		now := s.now().UTC()
		today := now.In(loc).Format(dateLayout)
		out = api.Recap{From: from, To: to, Timezone: tz, Items: make([]api.RecapRow, 0, len(p.staff))}
		for _, st := range p.staff {
			groups := groupDays(pair(effective(p.raw[st.ID]), now), loc)
			var t recapTotals
			outside, maxDist := locationTotals(p.raw[st.ID], localStart(a, loc), localStart(b.AddDate(0, 0, 1), loc))
			for _, date := range dates(from, to) {
				t.add(judge(date, groups[date], p.shiftOf(st.ID, date), p.settings, loc, today))
			}
			out.Items = append(out.Items, api.RecapRow{
				Staff: st, ScheduledDays: t.ScheduledDays, DaysPresent: t.DaysPresent, AbsentDays: t.AbsentDays,
				WorkedMin: t.WorkedMin, LateCount: t.LateCount, LateMin: t.LateMin, EarlyCount: t.EarlyCount,
				EarlyMin: t.EarlyMin, NeedsFixDays: t.NeedsFixDays, OvertimeMin: t.OvertimeMin,
				OutsideRadiusCount: outside, MaxDistanceM: maxDist,
			})
		}
		return nil
	})
	return out, err
}
