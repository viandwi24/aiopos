// Package api is the public surface of the module fnb.tables (MOD-01 Meja): what the HTTP layer and
// the sync wiring may call. Everything else of the module stays internal (module-system.md section 5).
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "fnb.tables"

// Permissions of the module (auth-and-roles.md section 4). The names are a contract.
const (
	PermManage    = "tables.manage"
	PermMoveOrder = "tables.move_order"
)

// Sync names: the entity a device pulls and the mutation it pushes.
const (
	EntityTable = "fnb_table"
	MutationSet = "fnb.tables.set"
)

// Limits (docs/specs/modules/fnb-tables.md).
const (
	MaxTablesPerBill   = 6
	MaxTablesPerOutlet = 200
	MaxCreateBatch     = 50
	MaxNameLen         = 40
)

// Roles of a table on a bill: where it was seated, and a table joined to it ("gabung").
const (
	RoleMain   = "main"
	RoleJoined = "joined"
)

// Status of a table, derived from its open bills.
const (
	StatusFree     = "free"
	StatusOccupied = "occupied"
)

// Problem codes. They never change once released.
var (
	ErrNotActive    = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNameTaken    = apperr.New(apperr.KindConflict, "table_name_taken", "Nama sudah dipakai")
	ErrTableInUse   = apperr.New(apperr.KindConflict, "table_in_use", "Meja masih dipakai")
	ErrTooMany      = apperr.New(apperr.KindUnprocessable, "too_many_tables", "Terlalu banyak meja")
	ErrUnknownArea  = apperr.New(apperr.KindNotFound, "area_not_found", "Area tidak ditemukan")
	ErrUnknownTable = apperr.New(apperr.KindNotFound, "table_not_found", "Meja tidak ditemukan")
	ErrInvalid      = apperr.New(apperr.KindUnprocessable, "invalid_payload", "Isi tidak valid")
)

// Rejection codes of the mutation fnb.tables.set (the device keeps a rejected one for review).
const (
	RejectInvalidPayload = "invalid_payload"
	RejectModuleOff      = "module_not_active"
	RejectUnknownActor   = "unknown_actor"
	RejectNotAllowed     = "forbidden"
	RejectUnknownOrder   = "unknown_order"
	RejectWrongScope     = "wrong_scope"
	RejectOrderNotOpen   = "order_not_open"
	RejectUnknownTable   = "unknown_table"
	RejectTooMany        = "too_many_tables"
)

// Area is a part of the floor of one outlet ("Lantai 1", "Teras").
type Area struct {
	ID        uuid.UUID
	OutletID  uuid.UUID
	Name      string
	Sort      int
	CreatedAt time.Time
}

// Bill is an open bill on a table.
type Bill struct {
	OrderID uuid.UUID
	Role    string
}

// Table is one table with the open bills on it. Status is StatusOccupied while Bills is not empty.
type Table struct {
	ID         uuid.UUID
	OutletID   uuid.UUID
	AreaID     *uuid.UUID
	AreaName   *string
	Name       string
	Seats      *int
	Sort       int
	ArchivedAt *time.Time
	Bills      []Bill
}

// Status derives the table status from its bills.
func (t Table) Status() string {
	if len(t.Bills) > 0 {
		return StatusOccupied
	}
	return StatusFree
}

// NewTable is one table of a create request. ID is a UUIDv7 made by the client.
type NewTable struct {
	ID     uuid.UUID
	AreaID *uuid.UUID
	Name   string
	Seats  *int
}

// TablePatch changes a table; nil leaves a field as it is. SetSeats and SetArea say a nil Seats or
// AreaID means "clear it".
type TablePatch struct {
	Name     *string
	Sort     *int
	Seats    *int
	SetSeats bool
	AreaID   *uuid.UUID
	SetArea  bool
}

// Service is the management side of the module (floor plan for the admin).
type Service interface {
	// Floor returns the areas and tables of the outlets (nil: every outlet, from auth.OutletScope.Filter),
	// tables with their open bills. ErrNotActive when the module is off.
	Floor(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID) ([]Area, []Table, error)
	// CreateArea adds an area. The same id and name again returns the area that exists.
	CreateArea(ctx context.Context, businessID uuid.UUID, a Area) (Area, error)
	UpdateArea(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, id uuid.UUID, name *string, sort *int) (Area, error)
	// ArchiveArea hides an area; its tables stay and lose the area.
	ArchiveArea(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, id uuid.UUID) error
	// CreateTables adds up to MaxCreateBatch tables in one transaction; an id that exists is skipped.
	CreateTables(ctx context.Context, businessID, outletID uuid.UUID, items []NewTable) ([]Table, error)
	UpdateTable(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, id uuid.UUID, p TablePatch) (Table, error)
	// ArchiveTable hides a table. ErrTableInUse while an open bill is on it.
	ArchiveTable(ctx context.Context, businessID uuid.UUID, scope auth.OutletScope, id uuid.UUID) error
}
