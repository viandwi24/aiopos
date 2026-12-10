// Package api is the public surface of the module insights.daily_tally (issue #42): what the HTTP
// layer may call. Everything else of the module stays internal (module-system.md section 5).
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "insights.daily_tally"

// ErrNotActive is returned when the business has the module switched off.
var ErrNotActive = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")

// Hour is one local hour of the day (0 to 23).
type Hour struct {
	Hour       int
	OrderCount int64
	Revenue    int64
}

// Day is the tally of one local day.
//
// Revenue is gross: the "total" of each paid order, before void and refund, which the server does
// not support yet. GrossOnly says so, and a client must show it next to the number.
type Day struct {
	Date       string // YYYY-MM-DD in Timezone
	Timezone   string
	GrossOnly  bool
	CountSince *time.Time // when the module was last switched on; nothing before that is counted
	OrderCount int64
	Revenue    int64
	Hours      []Hour // always 24 rows, by local hour
}

// Service reads the tally.
type Service interface {
	// Day returns the tally of one local day of the business in ctx. date is YYYY-MM-DD; empty means
	// today in the business time zone. outlets are the outlets to add up, from auth.OutletScope.Filter: nil
	// means every outlet, an empty list (a member with no outlet) means none. It returns ErrNotActive when
	// the module is off, and a 400 problem for a date that is not a date.
	Day(ctx context.Context, businessID uuid.UUID, date string, outlets []uuid.UUID) (Day, error)
}
