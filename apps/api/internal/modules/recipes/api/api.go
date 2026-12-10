// Package api is the public surface of the module fnb.recipes (MOD-03, docs/specs/modules/fnb-recipes.md):
// what the HTTP layer may call. Everything else of the module stays internal (module-system.md section 5).
//
// Quantities are whole numbers of the smallest unit (g, ml, pcs). Cost is whole rupiah per 1000 units.
// Nothing here is a float.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "fnb.recipes"

// Units of an ingredient.
const (
	UnitGram       = "g"
	UnitMilliliter = "ml"
	UnitPiece      = "pcs"
)

// Units lists the allowed units.
var Units = []string{UnitGram, UnitMilliliter, UnitPiece}

// Reasons of a movement (fnb_ingredient_movements.reason).
const (
	ReasonInitial      = "initial"
	ReasonReceive      = "receive"
	ReasonAdjustment   = "adjustment"
	ReasonOpname       = "opname"
	ReasonConsume      = "consume"
	ReasonVoidReturn   = "void_return"
	ReasonRefundReturn = "refund_return"
)

// Kinds of a manual movement a person records.
const (
	KindReceive    = "receive"    // barang masuk: adds, qty > 0
	KindAdjustment = "adjustment" // penyesuaian: signed, qty != 0
	KindCount      = "count"      // hitung fisik: qty is what is on the shelf now, >= 0
)

// MaxQty bounds every quantity the API accepts and every movement of a sale (one thousand tonnes in grams).
const MaxQty int64 = 1_000_000_000

// MaxCostPerK bounds cost_per_k (rupiah per 1000 units). With MaxQty and MaxRecipeLines the HPP sum
// of a recipe, 30 x 1e9 x 1e8, stays far below the bigint limit (9.2e18), so GET /fnb/hpp cannot overflow.
const MaxCostPerK int64 = 100_000_000

// MaxRecipeLines is the most ingredients one recipe may have.
const MaxRecipeLines = 30

// Errors. Codes are a contract: never rename.
var (
	ErrNotActive        = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNotFound         = apperr.New(apperr.KindNotFound, "not_found", "Tidak ditemukan")
	ErrUnknownVariant   = apperr.New(apperr.KindNotFound, "unknown_variant", "Menu tidak ditemukan")
	ErrNameTaken        = apperr.New(apperr.KindConflict, "ingredient_name_taken", "Nama bahan sudah dipakai")
	ErrMovementIDTaken  = apperr.New(apperr.KindConflict, "movement_id_taken", "ID gerakan sudah dipakai")
	ErrIngredientTaken  = apperr.New(apperr.KindConflict, "ingredient_id_taken", "ID bahan sudah dipakai")
	ErrArchived         = apperr.New(apperr.KindUnprocessable, "ingredient_archived", "Bahan sudah diarsipkan")
	ErrInvalidRecipe    = apperr.New(apperr.KindUnprocessable, "invalid_recipe", "Resep tidak valid")
	ErrInvalidIngredent = apperr.New(apperr.KindUnprocessable, "invalid_ingredient", "Data bahan tidak valid")
	ErrInvalidMovement  = apperr.New(apperr.KindUnprocessable, "invalid_movement", "Gerakan bahan tidak valid")
)

// Actor is who records a movement.
type Actor struct {
	MembershipID uuid.NullUUID
}

// Ingredient is one bahan baku with its balance.
type Ingredient struct {
	ID       uuid.UUID
	Name     string
	Unit     string
	CostPerK int64 // rupiah per 1000 units; 0 and hidden (HasCost false) for callers without recipes.manage
	HasCost  bool
	MinQty   int64
	OnHand   int64
	Low      bool // on_hand <= min_qty (min_qty > 0) or below zero
	Negative bool
	Archived bool
	Updated  time.Time
}

// IngredientFilter selects ingredients.
type IngredientFilter struct {
	LowOnly         bool
	IncludeArchived bool
	ShowCost        bool
}

// NewIngredient creates an ingredient. ID is a client UUIDv7. InitialQty > 0 writes an "initial" movement.
type NewIngredient struct {
	ID         uuid.UUID
	Name       string
	Unit       string
	CostPerK   int64
	MinQty     int64
	InitialQty int64
}

// IngredientPatch changes an ingredient; nil leaves a field as it is. The unit cannot change.
type IngredientPatch struct {
	Name     *string
	CostPerK *int64
	MinQty   *int64
	Archived *bool
}

// Movement is one line of the ingredient ledger.
type Movement struct {
	ID             uuid.UUID
	IngredientID   uuid.UUID
	IngredientName string
	Unit           string
	OutletID       uuid.NullUUID
	QtyDelta       int64
	Reason         string
	RefType        string
	RefID          uuid.NullUUID
	Note           string
	CreatedBy      uuid.NullUUID
	CreatedAt      time.Time
}

// MovementInput is a manual movement (receive, adjustment or physical count). ID is a client UUIDv7.
type MovementInput struct {
	ID           uuid.UUID
	IngredientID uuid.UUID
	Kind         string
	Qty          int64
	Note         string
}

// RecipeLine is one ingredient of a recipe, per one portion (one unit of the variant sold).
type RecipeLine struct {
	IngredientID uuid.UUID
	Qty          int64
	Name         string // filled on read
	Unit         string // filled on read
}

// HppRow is one menu (variant) with its cost of goods.
type HppRow struct {
	VariantID       uuid.UUID
	ProductID       uuid.UUID
	ProductName     string
	VariantName     string
	SKU             string
	Price           int64
	IngredientCount int64
	HasRecipe       bool
	Hpp             int64 // rupiah, only when HasRecipe
	Margin          int64 // price - hpp, only when HasRecipe
	MarginBP        *int64
}

// Service is the admin side of the module.
type Service interface {
	// Ingredients lists ingredients by name. 409 module_not_active when the module is off.
	Ingredients(ctx context.Context, businessID uuid.UUID, f IngredientFilter) ([]Ingredient, error)
	CreateIngredient(ctx context.Context, businessID uuid.UUID, actor Actor, in NewIngredient) (Ingredient, error)
	UpdateIngredient(ctx context.Context, businessID, id uuid.UUID, p IngredientPatch, showCost bool) (Ingredient, error)
	// Movements lists the ledger, newest first; ingredientID nil means every ingredient.
	Movements(ctx context.Context, businessID uuid.UUID, ingredientID *uuid.UUID, limit, offset int) ([]Movement, error)
	// Record writes a manual movement. The same ID sent again returns the same movement.
	Record(ctx context.Context, businessID uuid.UUID, actor Actor, in MovementInput) (Movement, error)
	Recipe(ctx context.Context, businessID, variantID uuid.UUID) ([]RecipeLine, error)
	// SetRecipe replaces the whole recipe of a variant; an empty list removes it.
	SetRecipe(ctx context.Context, businessID, variantID uuid.UUID, lines []RecipeLine) ([]RecipeLine, error)
	Hpp(ctx context.Context, businessID uuid.UUID) ([]HppRow, error)
}

// IngredientInfo is what a purchase order needs to know about an ingredient.
type IngredientInfo struct {
	ID       uuid.UUID
	Name     string
	Unit     string
	Archived bool
}

// PurchaseReceive is one ingredient line of a goods receipt (module inventory.purchasing, MOD-07).
// LineID is the receipt line id: it is the id of the movement, so the same line twice writes once.
// Qty is whole units (g, ml, pcs). UnitCost is whole rupiah per one unit; with UpdateCost the
// ingredient's cost_per_k becomes UnitCost x 1000 (skipped when that exceeds MaxCostPerK).
type PurchaseReceive struct {
	LineID       uuid.UUID
	ReceiptID    uuid.UUID
	Number       string
	IngredientID uuid.UUID
	Qty          int64
	UnitCost     int64
	UpdateCost   bool
	CreatedBy    uuid.NullUUID
	At           time.Time
}

// PurchaseReceiver is the part of the module the purchasing module uses, inside its transaction. The
// caller has checked that fnb.recipes is active.
type PurchaseReceiver interface {
	// IngredientInfo reads one ingredient; not found is ErrNotFound.
	IngredientInfo(ctx context.Context, tx pgx.Tx, businessID, id uuid.UUID) (IngredientInfo, error)
	// ReceivePurchase adds the quantity to the ingredient as a "receive" movement.
	ReceivePurchase(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, in PurchaseReceive) error
}
