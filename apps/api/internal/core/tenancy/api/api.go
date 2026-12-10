// Package api is the public surface of the tenancy domain (docs/specs/tenancy.md): creating a
// business with its first outlet, the businesses of an account, the settings preset and extra
// outlets. HTTP handlers see only this package.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Preset is the starting set of cashier screen choices of a business (CORE-02). The value is the
// key stored in business_settings.preset and sent to tablets; screens translate it to a label.
type Preset string

// The four presets of CORE-02, named like the business types they start from.
const (
	PresetFnb     Preset = "fnb"     // "Kafe dan restoran": open bills are labelled "Meja"
	PresetRetail  Preset = "retail"  // "Toko retail": search and barcode scan above the grid
	PresetService Preset = "service" // "Jasa dan salon"
	PresetOther   Preset = "other"   // "Lainnya"
)

// Valid reports whether p is one of the four presets.
func (p Preset) Valid() bool {
	switch p {
	case PresetFnb, PresetRetail, PresetService, PresetOther:
		return true
	}
	return false
}

// PresetFor is the preset a new business starts with: the one that carries the name of its type.
func PresetFor(businessType string) Preset {
	if p := Preset(businessType); p.Valid() {
		return p
	}
	return PresetOther
}

// PresetDefaults are the cashier settings a new business starts with, by preset (docs/specs/tenancy.md CORE-02).
// They are only the first values: the owner changes them in Pengaturan, and changing the preset later does not
// touch them.
type PresetDefaults struct {
	OrderTypesEnabled bool // the "Makan di sini / Bawa pulang / Antar" picker on the cashier
	RequireShift      bool // a shift must be open before the first sale
}

// PresetDefaultsFor is the simplest start per preset: food and drink (tables, takeaway, a drawer to reconcile)
// keeps both on; retail, services and other start without the order-type picker and without a required shift.
func PresetDefaultsFor(p Preset) PresetDefaults {
	if p == PresetFnb {
		return PresetDefaults{OrderTypesEnabled: true, RequireShift: true}
	}
	return PresetDefaults{}
}

// Business types the schema allows (businesses.business_type).
var BusinessTypes = map[string]bool{"fnb": true, "retail": true, "service": true, "other": true}

// Plans (businesses.plan).
const (
	PlanFree = "free"
	PlanGrow = "grow"
)

// Limits of text and of an account.
const (
	DefaultTimezone = "Asia/Jakarta"
	MaxNameLen      = 120
	MaxOutletName   = 80
	MaxAddressLen   = 300
	MaxPhoneLen     = 30
)

// Limits are the numbers a deployment may tune (config MAX_BUSINESSES_PER_ACCOUNT and
// FREE_PLAN_MAX_OUTLETS). They are assumptions until the user confirms them (issue #19).
type Limits struct {
	// MaxBusinessesPerAccount is how many businesses one account may own. It stops abuse, not
	// real owners.
	MaxBusinessesPerAccount int
	// FreePlanMaxOutlets is how many active outlets the free plan allows.
	FreePlanMaxOutlets int
}

// Default limits.
const (
	DefaultMaxBusinessesPerAccount = 10
	DefaultFreePlanMaxOutlets      = 1
)

// DefaultLimits are used when the deployment sets nothing.
func DefaultLimits() Limits {
	return Limits{MaxBusinessesPerAccount: DefaultMaxBusinessesPerAccount, FreePlanMaxOutlets: DefaultFreePlanMaxOutlets}
}

// Problem codes (docs/architecture/api-conventions.md section 3).
var (
	ErrBusinessExists = apperr.New(apperr.KindConflict, "business_exists", "Usaha dengan id ini sudah ada").
				WithDetail("Id usaha sudah dipakai. Kirim ulang dengan Idempotency-Key yang sama bila ini percobaan yang sama, atau pakai id baru.")
	ErrOutletExists = apperr.New(apperr.KindConflict, "outlet_exists", "Outlet dengan id ini sudah ada")
	ErrOutletCode   = apperr.New(apperr.KindConflict, "outlet_code_taken", "Kode outlet sudah dipakai").
			WithDetail("Pakai kode lain: kode outlet unik dalam satu usaha.")
	ErrBusinessLimit = apperr.New(apperr.KindUnprocessable, "business_limit", "Batas jumlah usaha tercapai")
	ErrOutletLimit   = apperr.New(apperr.KindConflict, "plan_outlet_limit", "Paket gratis hanya untuk satu outlet").
				WithDetail("Paket gratis dibatasi satu outlet aktif. Naikkan paket untuk menambah outlet.")
	ErrOutletArchived = apperr.New(apperr.KindConflict, "outlet_archived", "Outlet sudah diarsipkan").
				WithDetail("Pulihkan outlet dulu sebelum mengubahnya.")
	ErrOutletLastActive = apperr.New(apperr.KindConflict, "outlet_last_active", "Outlet aktif terakhir tidak bisa diarsipkan").
				WithDetail("Usaha harus punya minimal satu outlet aktif. Tambah outlet lain dulu.")
	ErrOutletNotFound = apperr.ErrNotFound.WithDetail("Outlet tidak ditemukan.")
)

// OutletInput is the first outlet of a business, or an extra one. When creating a business every field may be
// empty: the server then makes the id, names the outlet after the business and derives a code (DefaultFirstOutlet).
type OutletInput struct {
	ID      uuid.UUID
	Name    string
	Code    string
	Address string // optional
	Phone   string // optional
}

// Outlet is an outlet as the API returns it.
type Outlet struct {
	ID         uuid.UUID
	Name       string
	Code       string
	Address    *string    // nil when not set
	Phone      *string    // nil when not set
	ArchivedAt *time.Time // nil while active
}

// OutletPatch changes only the fields that are set. An empty Address or Phone clears it. The code
// cannot change: tablets already print it in offline receipt numbers.
type OutletPatch struct {
	Name    *string
	Address *string
	Phone   *string
}

// BusinessPatch changes only the fields that are set.
type BusinessPatch struct {
	Name     *string
	Timezone *string // IANA name
}

// CreateBusinessInput is the three things the owner is asked for, plus the ids the client picked so
// that a repeat of the same request is recognised.
type CreateBusinessInput struct {
	ID           uuid.UUID
	Name         string
	BusinessType string
	Timezone     string // IANA name; empty means DefaultTimezone
	Outlet       OutletInput
}

// Business is a business of the account, as the API returns it.
type Business struct {
	ID           uuid.UUID
	Name         string
	BusinessType string
	Role         string
	Plan         string
	Preset       Preset
	Timezone     string
	CreatedAt    time.Time
	Outlet       *Outlet // only in the answer to creating it
}

// Service is what the HTTP layer calls.
type Service interface {
	// CreateBusiness makes the business, its settings, its first outlet and the owner membership of
	// the signed-in account in one transaction. The account is the principal in ctx; no business
	// has to be chosen. The preset follows the business type.
	CreateBusiness(ctx context.Context, in CreateBusinessInput) (Business, error)
	// ListBusinesses returns the businesses the signed-in account is an active member of.
	ListBusinesses(ctx context.Context) ([]Business, error)
	// SetPreset changes the preset of the business of ctx and nothing else.
	SetPreset(ctx context.Context, p Preset) (Preset, error)
	// CreateOutlet adds an outlet to the business of ctx, within the limit of its plan.
	CreateOutlet(ctx context.Context, in OutletInput) (Outlet, error)
	// UpdateBusiness renames the business of ctx or changes its time zone. A change is audited and
	// tells tablets (change_log entity "settings") in the same transaction; no change writes nothing.
	UpdateBusiness(ctx context.Context, p BusinessPatch) (Business, error)
	// UpdateOutlet changes the name, address or phone of an active outlet, the same way.
	UpdateOutlet(ctx context.Context, id uuid.UUID, p OutletPatch) (Outlet, error)
	// ArchiveOutlet archives an outlet and revokes its active devices in one transaction. The last
	// active outlet cannot be archived. Archiving an archived outlet changes nothing.
	ArchiveOutlet(ctx context.Context, id uuid.UUID) (Outlet, error)
	// RestoreOutlet makes an archived outlet active again, within the limit of the plan.
	RestoreOutlet(ctx context.Context, id uuid.UUID) (Outlet, error)
}
