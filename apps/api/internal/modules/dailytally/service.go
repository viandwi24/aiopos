package dailytally

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/dailytally/api"
	"pos/api/internal/modules/dailytally/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Service reads the tally of a business. It implements api.Service.
type Service struct {
	run      *tenant.Runner
	modules  platform.Modules
	business platform.Business
	now      func() time.Time
}

var _ api.Service = (*Service)(nil)

// NewService returns the reader. now is time.Now in production; tests pass a fixed clock.
func NewService(run *tenant.Runner, modules platform.Modules, business platform.Business, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{run: run, modules: modules, business: business, now: now}
}

// Day implements api.Service.
func (s *Service) Day(ctx context.Context, businessID uuid.UUID, date string, outlets []uuid.UUID) (api.Day, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var (
		out    api.Day
		active bool
		since  *time.Time
	)
	list, err := s.modules.List(ctx, businessID)
	if err != nil {
		return api.Day{}, err
	}
	for _, m := range list {
		if m.Key == api.Key {
			active, since = m.Active(), m.EnabledAt
		}
	}
	if !active {
		return api.Day{}, api.ErrNotActive.WithDetail("Nyalakan modul Ringkasan harian lebih dulu.")
	}

	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		tz, err := s.business.Timezone(ctx, tx)
		if err != nil {
			return err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return fmt.Errorf("business time zone %q: %w", tz, err)
		}
		if date == "" {
			date = s.now().In(loc).Format("2006-01-02")
		}
		from, to, err := dayRange(date, loc)
		if err != nil {
			return apperr.ErrBadRequest.WithDetail("%s", err.Error())
		}
		rows, err := store.New(tx).HoursBetween(ctx, store.HoursBetweenParams{BusinessID: businessID, FromTs: from, ToTs: to, OutletIds: outlets})
		if err != nil {
			return fmt.Errorf("tally hours: %w", err)
		}
		out = api.Day{Date: date, Timezone: tz, GrossOnly: true, CountSince: since, Hours: make([]api.Hour, 24)}
		for h := range out.Hours {
			out.Hours[h].Hour = h
		}
		// A bucket is a UTC hour; its local hour is where it starts. Zones that are not whole hours
		// away from UTC (India, Nepal) put a bucket across two local hours: the count goes to the hour
		// it starts in. Indonesia (+7, +8, +9) is exact.
		for _, r := range rows {
			h := &out.Hours[r.HourStart.In(loc).Hour()]
			h.OrderCount += r.OrderCount
			h.Revenue += r.Revenue
			out.OrderCount += r.OrderCount
			out.Revenue += r.Revenue
		}
		return nil
	})
	return out, err
}
