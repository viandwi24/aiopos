// Package api is the public surface of the staff domain (docs/specs/staff.md): people who work at a
// till, their role, permissions and PIN. HTTP handlers and other domains see only this package.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Change log entity written by this domain: one row per membership a tablet may need. A device
// receives the entity (with the PIN hash) for staff who are active and allowed at its outlet, and
// an archive when the person is disabled or no longer allowed there.
const (
	EntityStaff = "staff"
	OpUpsert    = "upsert"
	OpArchive   = "archive"
)

// Limits.
const (
	MaxNameLen = 80
	// StrongPINLen is the PIN length of every role above cashier (auth-and-roles.md section 3).
	StrongPINLen = 6
	MinPINLen    = 4
)

// Errors with a code the apps match on (api-conventions.md section 3). Never rename a code.
var (
	ErrIDTaken   = apperr.New(apperr.KindConflict, "id_taken", "ID sudah dipakai")
	ErrPINLength = apperr.New(apperr.KindUnprocessable, "pin_length", "Panjang PIN tidak sesuai peran").
			WithDetail("Pemilik, manajer, dan supervisor memakai PIN 6 digit; kasir 4 sampai 6 digit.")
	ErrPINRequired = apperr.New(apperr.KindUnprocessable, "pin_required", "PIN wajib diisi").
			WithDetail("Staf yang diaktifkan lagi atau berganti peran perlu PIN baru.")
	ErrLastOwner = apperr.New(apperr.KindUnprocessable, "last_owner", "Pemilik terakhir tidak bisa dinonaktifkan atau diturunkan")
	ErrSelf      = apperr.New(apperr.KindUnprocessable, "cannot_disable_self", "Anda tidak bisa menonaktifkan diri sendiri")
	ErrGrant     = apperr.New(apperr.KindForbidden, "cannot_grant", "Tidak bisa memberi izin yang tidak Anda miliki")
	ErrOutlet    = apperr.New(apperr.KindUnprocessable, "outlet_invalid", "Outlet tidak ditemukan").
			WithDetail("Pilih minimal satu outlet yang aktif di usaha ini, atau pilih semua outlet.")
)

// Staff is one person as the admin sees them. The PIN is never part of it.
type Staff struct {
	ID                uuid.UUID
	DisplayName       string
	Role              auth.Role
	Status            string // active or disabled
	HasLogin          bool
	HasPIN            bool
	AllOutlets        bool
	OutletIDs         []uuid.UUID
	PermissionsAdd    []string
	PermissionsRemove []string
	DiscountLimitBP   int32
}

// CreateStaff adds a person: a name, a role and a PIN (CORE-05 rule 1). No email or password.
type CreateStaff struct {
	ID                uuid.UUID
	DisplayName       string
	Role              auth.Role // manager, supervisor or cashier
	PIN               string
	AllOutlets        bool
	OutletIDs         []uuid.UUID
	PermissionsAdd    []string
	PermissionsRemove []string
	// DiscountLimitBP sets the manual discount ceiling at once (CORE-12), with the same rule as
	// UpdateStaff (cannot_grant above the caller's own). Unset: the default of the role.
	DiscountLimitBP *int32
}

// UpdateStaff changes the fields that are set. A nil field is left alone.
type UpdateStaff struct {
	DisplayName       *string
	Role              *auth.Role
	PIN               *string // sets a new PIN (forgotten PIN)
	Status            *string // active or disabled; disabling also removes the PIN
	AllOutlets        *bool
	OutletIDs         *[]uuid.UUID
	PermissionsAdd    *[]string
	PermissionsRemove *[]string
	// DiscountLimitBP sets the manual discount ceiling (basis points, CORE-12). A caller other than
	// the owner hands out no more than its own ceiling (cannot_grant). Unset with a new role: the
	// default of that role.
	DiscountLimitBP *int32
}

// MaxDiscountLimitBP is 100%.
const MaxDiscountLimitBP = 10000

// DefaultDiscountLimitBP is the discount ceiling of a new person by role (CORE-12): the cashier 0,
// supervisor 20%, manager 50%, owner 100%. It is stored per person, so the owner can change it.
func DefaultDiscountLimitBP(r auth.Role) int32 {
	switch r {
	case auth.RoleOwner:
		return 10000
	case auth.RoleManager:
		return 5000
	case auth.RoleSupervisor:
		return 2000
	}
	return 0
}

// PINLengthOK reports whether a PIN of n digits is allowed for the role.
func PINLengthOK(r auth.Role, n int) bool {
	if r == auth.RoleCashier {
		return n >= MinPINLen && n <= StrongPINLen
	}
	return n == StrongPINLen
}

// Service is the staff list as the HTTP layer uses it. The business and the acting member are the
// ones in the context (authentication), never arguments a caller can choose.
//
// Changing staff is allowed online only. Every write records a change_log entry so tablets receive
// the new state (and PIN hash) on their next pull.
type Service interface {
	List(ctx context.Context) ([]Staff, error)
	Create(ctx context.Context, in CreateStaff) (Staff, error)
	Update(ctx context.Context, id uuid.UUID, in UpdateStaff) (Staff, error)
}

// DeviceStaff is the JSON a tablet stores for one person, documented in
// docs/architecture/offline-sync.md section 2. It is the sync data of entity "staff".
type DeviceStaff struct {
	ID              uuid.UUID  `json:"id"`
	DisplayName     string     `json:"display_name"`
	Role            auth.Role  `json:"role"`
	PINHash         string     `json:"pin_hash"`
	PINLength       int16      `json:"pin_length"`
	PINUpdatedAt    *time.Time `json:"pin_updated_at"`
	Permissions     []string   `json:"permissions"`
	DiscountLimitBP int32      `json:"discount_limit_bp"`
}
