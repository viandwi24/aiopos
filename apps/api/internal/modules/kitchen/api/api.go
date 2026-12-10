// Package api is the public surface of the module fnb.kitchen (MOD-02, docs/specs/modules/fnb-kitchen.md):
// what the HTTP layer and the sync wiring may use. Everything else stays internal (module-system.md section 5).
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "fnb.kitchen"

// Sync names (offline-sync.md): two entities a device pulls and two mutations it pushes.
const (
	EntityTicket  = "fnb_kitchen_ticket"
	EntityStation = "fnb_kitchen_station"

	MutationTicketStatus = "fnb.kitchen.ticket_status"
	MutationResend       = "fnb.kitchen.resend"
)

// Events this module reads and announces (events.md section 4).
const (
	EventSentToKitchen = "order.sent_to_kitchen"
	EventLineReady     = "order.line_ready"
	EventOrderReady    = "order.ready"
)

// Ticket status.
const (
	StatusNew       = "new"
	StatusReady     = "ready"
	StatusDone      = "done"
	StatusCancelled = "cancelled"
)

// Rejection codes of the mutations.
const (
	RejectInvalidPayload = "invalid_payload"
	RejectUnknownTicket  = "unknown_ticket"
	RejectUnknownLine    = "unknown_line"
	RejectUnknownActor   = "unknown_actor"
	RejectNotActive      = "module_not_active"
)

// ErrNotActive is returned when the business has the module switched off.
var ErrNotActive = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")

// Problem codes of the admin API.
var (
	ErrStationNotFound = apperr.New(apperr.KindNotFound, "station_not_found", "Stasiun tidak ditemukan")
	ErrStationNameUsed = apperr.New(apperr.KindConflict, "station_name_used", "Nama stasiun sudah dipakai")
	ErrLastStation     = apperr.New(apperr.KindConflict, "last_station", "Stasiun terakhir tidak bisa diarsipkan")
	ErrUnknownCategory = apperr.New(apperr.KindUnprocessable, "unknown_category", "Kategori tidak dikenal")
	ErrStationIDTaken  = apperr.New(apperr.KindConflict, "station_id_taken", "ID stasiun sudah dipakai")
)

// Station is one place that makes food or drinks: Dapur, Bar.
type Station struct {
	ID           uuid.UUID
	Name         string
	PrinterName  string
	AutoPrint    bool
	LateAfterMin int
	IsDefault    bool
	CategoryIDs  []uuid.UUID
}

// StationInput creates or changes a station. Nil fields stay as they are on a change.
type StationInput struct {
	ID           uuid.UUID // create only: made on the client (UUIDv7)
	Name         *string
	PrinterName  *string
	AutoPrint    *bool
	LateAfterMin *int
	CategoryIDs  *[]uuid.UUID
	Archived     *bool
}

// Summary is the day's kitchen numbers for the owner card.
type Summary struct {
	Date       string
	Timezone   string
	Tickets    int64
	Waiting    int64
	AvgWaitSec int64
	MaxWaitSec int64
}

// Service is the admin side of the module.
type Service interface {
	// Stations lists the active stations with their categories. 409 module_not_active when off.
	Stations(ctx context.Context, businessID uuid.UUID) ([]Station, error)
	// CreateStation adds a station. The first one a business makes becomes the default station
	// (the one that takes every category nobody mapped) only when none exists yet.
	CreateStation(ctx context.Context, businessID uuid.UUID, in StationInput) (Station, error)
	// UpdateStation changes or archives a station.
	UpdateStation(ctx context.Context, businessID uuid.UUID, id uuid.UUID, in StationInput) (Station, error)
	// Summary counts the tickets made on one local day for the outlets in outlets (nil: all).
	Summary(ctx context.Context, businessID uuid.UUID, date string, outlets []uuid.UUID) (Summary, error)
}

// NowFn is time.Now, replaceable in tests.
type NowFn func() time.Time
