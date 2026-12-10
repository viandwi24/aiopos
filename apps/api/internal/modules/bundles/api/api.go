// Package api is the public surface of the module retail.bundles (PAR-17 "Paket", docs/specs/modules/retail-bundles.md):
// what the HTTP layer and the sync wiring may call. Everything else of the module stays internal (module-system.md
// section 5).
package api

import (
	"context"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registries.
const Key = "retail.bundles"

// EntityBundle is the sync entity this module serves to devices: one record per bundle product; the id is the product id.
const EntityBundle = "bundle"

// Limits of one bundle.
const (
	MaxComponents = 30
	MaxQty        = 1000
)

// Problems of the admin API (api-conventions.md section 3).
var (
	ErrNotActive = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNotFound  = apperr.New(apperr.KindNotFound, "bundles_not_found", "Paket tidak ditemukan")
	ErrInvalid   = apperr.New(apperr.KindUnprocessable, "bundles_invalid", "Isian paket tidak valid")
)

// Component is one variant a bundle holds, with Qty of it per bundle. The names, cost and stock are read-only
// context for the admin; OnHand is decimal text summed over the outlets, empty when the component's stock is not tracked.
type Component struct {
	VariantID   uuid.UUID
	Qty         int32
	ProductName string
	VariantName string
	SKU         string
	Cost        *int64
	TrackStock  bool
	OnHand      string
}

// Bundle is a bundle product with its components. Available is how many bundles the lowest tracked component can
// still make (its on-hand divided by its quantity per bundle, rounded down, zero when negative); nil when no component
// is tracked. CostTotal is the sum of the components' cost now; CostComplete is false when a component has no cost
// (the total then leaves it out). Selling is never blocked by Available (stock may go below zero).
type Bundle struct {
	ProductID    uuid.UUID
	ProductName  string
	Price        int64
	TrackStock   bool
	Components   []Component
	Available    *int64
	CostTotal    int64
	CostComplete bool
}

// ComponentInput is one component to save.
type ComponentInput struct {
	VariantID uuid.UUID
	Qty       int32
}

// Actor is who changes something in the admin.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Service is the admin side of the module. Every method answers ErrNotActive when the module is off.
type Service interface {
	List(ctx context.Context, businessID uuid.UUID) ([]Bundle, error)
	Get(ctx context.Context, businessID, productID uuid.UUID) (Bundle, error)
	// Put makes the product a bundle of exactly these components (replacing any earlier ones).
	Put(ctx context.Context, businessID, productID uuid.UUID, components []ComponentInput, by Actor) (Bundle, error)
	// Remove makes the product a plain product again; sales already made keep their components.
	Remove(ctx context.Context, businessID, productID uuid.UUID, by Actor) error
}
