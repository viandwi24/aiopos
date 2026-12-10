// Package api is the public surface of the module retail.units (PAR-06 "Satuan dan grosir"): what the HTTP layer and
// the sync wiring may call. Everything else of the module stays internal (module-system.md section 5).
package api

import (
	"context"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registries.
const Key = "retail.units"

// MutationLines is the push type that names the unit of each line of a sold order (offline-sync.md section 3).
const MutationLines = "retail.units.lines"

// EntityVariantUnits is the sync entity this module serves to devices: one record per variant that has units; the
// id is the variant id.
const EntityVariantUnits = "variant_units"

// Codes of a rejected retail.units.lines (unprocessable): shown in the device's "Perlu ditinjau" list.
const (
	RejectInvalidPayload = "invalid_payload"
	RejectModuleInactive = "module_inactive"
	RejectUnknownOrder   = "unknown_order" // the order is not on the server (units belong to a sale that is)
	RejectUnknownLine    = "unknown_line"  // a line is not a line of that order
	RejectWrongScope     = "wrong_scope"   // the order belongs to another outlet than the device's
)

// Review codes of an applied retail.units.lines.
const (
	// ReviewPriceUnverified: the unit price of a line is not what the unit and the quantity allow (the unit is unknown
	// or archived, or the price differs from the unit price or the tier). The sale is stored either way.
	ReviewPriceUnverified = "price_unverified"
)

// Problems of the admin API (api-conventions.md section 3).
var (
	ErrNotActive    = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNotFound     = apperr.New(apperr.KindNotFound, "units_not_found", "Barang atau satuan tidak ditemukan")
	ErrInvalid      = apperr.New(apperr.KindUnprocessable, "units_invalid", "Isian satuan tidak valid")
	ErrBarcodeTaken = apperr.New(apperr.KindConflict, "units_barcode_taken", "Barcode sudah dipakai barang lain")
)

// Tier is a wholesale tier: from MinQtyMilli (thousandths of the unit) the unit price is Price.
type Tier struct {
	MinQtyMilli int64
	Price       int64
}

// OutletPrice is the price of an extra unit at one outlet; without one the outlet sells the unit at Unit.Price.
// Wholesale tiers are not changed by it.
type OutletPrice struct {
	OutletID uuid.UUID
	Price    int64
}

// Unit is an extra unit of a variant. FactorMilli is how many base units one holds, in thousandths.
type Unit struct {
	ID          uuid.UUID
	Name        string
	FactorMilli int64
	Price       int64
	Barcode     *string
	Tiers       []Tier
	// OutletPrices: in a Get always set (maybe empty). In a Put, nil leaves the unit's outlet prices as they are and a
	// list (maybe empty) replaces them.
	OutletPrices []OutletPrice
}

// VariantUnits is the unit setup of one variant. Configured is false (and the rest empty) for a plain variant.
type VariantUnits struct {
	VariantID   uuid.UUID
	ProductID   uuid.UUID
	ProductName string
	VariantName string
	SKU         string
	BasePrice   int64
	Configured  bool
	BaseUnit    string
	BaseTiers   []Tier
	Units       []Unit
}

// VariantSummary is one row of the list.
type VariantSummary struct {
	VariantID   uuid.UUID
	ProductID   uuid.UUID
	ProductName string
	VariantName string
	SKU         string
	BasePrice   int64
	BaseUnit    string
	UnitsCount  int32
	TiersCount  int32
}

// Input replaces the whole setup of a variant.
type Input struct {
	BaseUnit  string
	BaseTiers []Tier
	Units     []Unit
}

// Actor is who changes something in the admin.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Service is the admin side of the module. Every method answers ErrNotActive when the module is off.
type Service interface {
	List(ctx context.Context, businessID uuid.UUID) ([]VariantSummary, error)
	Get(ctx context.Context, businessID, variantID uuid.UUID) (VariantUnits, error)
	Put(ctx context.Context, businessID, variantID uuid.UUID, in Input, by Actor) (VariantUnits, error)
	Remove(ctx context.Context, businessID, variantID uuid.UUID, by Actor) error
}
