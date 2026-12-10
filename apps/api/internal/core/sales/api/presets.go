package api

import (
	"context"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// EntityDiscountPreset is the change_log entity of a ready-made discount a tablet downloads (PAR-02). The
// entity id is discount_presets.id; only enabled presets are served, so a disabled or archived one arrives
// as archive.
const EntityDiscountPreset = "discount_preset"

// Kinds and scopes of a preset. A preset only pre-fills a normal discount: the kind and value are the ones of
// order_discounts, and the amount is still computed by sales/money.
const (
	PresetKindPercent = "percent"
	PresetKindAmount  = "amount"

	PresetScopeOrder = "order"
	PresetScopeLine  = "line"
	PresetScopeBoth  = "both"
)

// Limits of a preset.
const (
	MaxPresets          = 50
	MaxPresetNameLength = 60
	// MaxPresetPercentBP is 100% in basis points, the same ceiling as a typed discount.
	MaxPresetPercentBP = 10_000
	// MaxPresetAmount keeps a rupiah value far from int64 overflow; the sale checks the amount against its own base.
	MaxPresetAmount = 1_000_000_000_000
)

// Preset is one ready-made discount as the admin sees it. Value: basis points for percent, rupiah for amount.
type Preset struct {
	ID      uuid.UUID
	Name    string
	Kind    string
	Value   int64
	Scope   string
	Enabled bool
	Sort    int32
}

// PresetInput creates a preset.
type PresetInput struct {
	Name  string
	Kind  string
	Value int64
	Scope string // empty = both
}

// PresetPatch changes a preset: only the fields that are set.
type PresetPatch struct {
	Name    *string
	Kind    *string
	Value   *int64
	Scope   *string
	Enabled *bool
}

// PresetActor is who changes presets: the member (or the account when it has no membership).
type PresetActor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Problem codes of the preset admin (docs/architecture/api-conventions.md section 3). Never rename one.
var (
	ErrPresetNotFound      = apperr.New(apperr.KindNotFound, "discount_preset_not_found", "Diskon siap pakai tidak ditemukan")
	ErrPresetLimit         = apperr.New(apperr.KindConflict, "discount_preset_limit", "Diskon siap pakai sudah terlalu banyak")
	ErrPresetNameTaken     = apperr.New(apperr.KindConflict, "discount_preset_name_taken", "Nama diskon siap pakai sudah dipakai")
	ErrPresetOrderMismatch = apperr.New(apperr.KindUnprocessable, "discount_preset_order_mismatch", "Urutan harus memuat semua diskon siap pakai tepat sekali")
)

// Presets manages the ready-made discounts of a business. Every change writes change_log (entity
// EntityDiscountPreset) and an audit entry in the same transaction, so tablets receive it on the next pull.
type Presets interface {
	List(ctx context.Context, businessID uuid.UUID) ([]Preset, error)
	Create(ctx context.Context, businessID uuid.UUID, in PresetInput, by PresetActor) (Preset, error)
	Update(ctx context.Context, businessID uuid.UUID, id uuid.UUID, patch PresetPatch, by PresetActor) (Preset, error)
	Archive(ctx context.Context, businessID uuid.UUID, id uuid.UUID, by PresetActor) (Preset, error)
	Reorder(ctx context.Context, businessID uuid.UUID, ids []uuid.UUID, by PresetActor) ([]Preset, error)
}
