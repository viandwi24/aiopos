// Package api is the public surface of the module loyalty.promo (MOD-05): what the HTTP layer and
// the sync wiring may call. Everything else of the module stays internal (module-system.md section 5).
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Key is the module key in business_modules and in the frontend registries.
const Key = "loyalty.promo"

// MutationRedeem is the push type that takes points from a customer for a sale (offline-sync.md section 3).
const MutationRedeem = "loyalty.redeem"

// Sync entities this module serves to devices.
const (
	EntityProgram = "loyalty_program" // one record: settings and tiers
	EntityPromo   = "loyalty_promo"   // one per promo
	EntityBalance = "loyalty_balance" // one per customer with points; id = the customer id
)

// Reason prefixes of the order discounts this module makes. The core exempts a discount whose reason
// starts with ModuleDiscountPrefix from the giver's discount limit (sales/api.ModuleDiscountPrefix).
const (
	ReasonRedeemPrefix = "modul:poin:"
	ReasonPromoPrefix  = "modul:promo:"
	// ReasonRewardPrefix marks a line made free by a reward item (PAR-12): a 100% line discount, "modul:hadiah:<reward id>".
	ReasonRewardPrefix = "modul:hadiah:"
)

// Codes of a rejected loyalty.redeem (unprocessable): shown in the device's "Perlu ditinjau" list.
const (
	RejectInvalidPayload     = "invalid_payload"
	RejectInsufficientPoints = "insufficient_points" // the balance on the server is below the points redeemed
	RejectUnknownCustomer    = "unknown_customer"
	RejectUnknownActor       = "unknown_actor"
	RejectModuleInactive     = "module_inactive"
	RejectInactiveMember     = "inactive_member"         // the owner switched the customer off (PAR-12)
	RejectUnknownOrder       = "unknown_order"           // the order is not on the server (a redeem needs its sale)
	RejectOrderCustomer      = "order_customer_mismatch" // the order belongs to another customer
)

// Review codes of an applied loyalty.redeem.
const ReviewActorPermission = "actor_permission" // the cashier lacks loyalty.redeem

// ReviewRedeemMismatch: the order already has a redemption (taken with the sale) with other points or customer.
const ReviewRedeemMismatch = "redeem_mismatch"

// Problems of the admin API (api-conventions.md section 3).
var (
	ErrNotActive = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNotFound  = apperr.New(apperr.KindNotFound, "loyalty_not_found", "Data loyalti tidak ditemukan")
	ErrInvalid   = apperr.New(apperr.KindUnprocessable, "loyalty_invalid", "Isian loyalti tidak valid")
	ErrTierTaken = apperr.New(apperr.KindConflict, "loyalty_tier_taken", "Sudah ada tingkat dengan batas poin itu")
	// ErrRuleTaken: a product or category has one rule at a time.
	ErrRuleTaken   = apperr.New(apperr.KindConflict, "loyalty_rule_taken", "Produk atau kategori itu sudah punya aturan poin")
	ErrImportFile  = apperr.New(apperr.KindUnprocessable, "import_file_invalid", "Berkas impor tidak bisa dibaca")
	ErrTooManyRows = apperr.New(apperr.KindUnprocessable, "import_too_many_rows", "Berkas melebihi 5.000 baris")
)

// Settings are the rules of the program. Zero value fields never occur: a business without a row gets
// the defaults with IsDefault set.
type Settings struct {
	EarnAmount      int64
	EarnPoints      int32
	RedeemValue     int64
	RedeemMinPoints int32
	RedeemMaxBP     int32
	IsDefault       bool
	UpdatedAt       *time.Time
}

// Tier is a member tier by lifetime points.
type Tier struct {
	ID           uuid.UUID
	Name         string
	MinPoints    int64
	MultiplierBP int32
}

// TierInput creates or changes a tier. Archived removes it from use (never deleted).
type TierInput struct {
	Name         string
	MinPoints    int64
	MultiplierBP int32
	Archived     bool
}

// Promo is a scheduled promo.
type Promo struct {
	ID          uuid.UUID
	Name        string
	Active      bool
	StartsOn    *string // YYYY-MM-DD, business-local
	EndsOn      *string
	DaysMask    int32
	StartMinute *int32
	EndMinute   *int32
	MinSubtotal int64
	MembersOnly bool
	Scope       string // order or items
	CategoryID  *uuid.UUID
	ProductID   *uuid.UUID
	RewardKind  string // percent or amount
	RewardValue int64
	Archived    bool
	CreatedAt   time.Time
}

// PromoInput creates or changes a promo; ID is set by the caller (client UUIDv7) on create.
type PromoInput struct {
	Name        string
	Active      bool
	StartsOn    *string
	EndsOn      *string
	DaysMask    int32
	StartMinute *int32
	EndMinute   *int32
	MinSubtotal int64
	MembersOnly bool
	Scope       string
	CategoryID  *uuid.UUID
	ProductID   *uuid.UUID
	RewardKind  string
	RewardValue int64
	Archived    bool
}

// PointRule is a rule "points per product or category" (PAR-12). TargetName is the product or category name.
type PointRule struct {
	ID         uuid.UUID
	Scope      string // product or category
	ProductID  *uuid.UUID
	CategoryID *uuid.UUID
	TargetName string
	Mode       string // per_unit or per_amount
	Points     int32
	Amount     *int64 // rupiah per Points, per_amount only
	Active     bool
	CreatedAt  time.Time
}

// PointRuleInput changes what a rule gives (what it points at stays). Archived removes it from use.
type PointRuleInput struct {
	Mode     string
	Points   int32
	Amount   *int64
	Active   bool
	Archived bool
}

// PointRuleCreate makes a rule: Scope says whether ProductID or CategoryID is the target.
type PointRuleCreate struct {
	Scope      string
	ProductID  *uuid.UUID
	CategoryID *uuid.UUID
	PointRuleInput
}

// Reward is an item points can buy (PAR-12): a variant and its cost in points.
type Reward struct {
	ID          uuid.UUID
	Name        string
	VariantID   uuid.UUID
	ProductID   uuid.UUID
	ProductName string
	VariantName string
	PointsCost  int32
	Active      bool
	CreatedAt   time.Time
}

// RewardInput creates or changes a reward.
type RewardInput struct {
	Name       string
	VariantID  uuid.UUID
	PointsCost int32
	Active     bool
	Archived   bool
}

// Modes of a points file: set the balance to the value, or add the value to it.
const (
	ImportSet = "set"
	ImportAdd = "add"
)

// PointsImportRequest is a points file (.xlsx or .csv). Note is the reason written on every correction row.
type PointsImportRequest struct {
	FileName string
	Data     []byte
	Mode     string
	Note     string
	DryRun   bool
}

// PointsImportError is a wrong cell of a points file; Row counts like the spreadsheet (header = 1).
type PointsImportError struct {
	Row     int
	Column  string
	Code    string
	Message string
}

// PointsImportResult is the report of an import. Nothing is written when Errors is not empty or on a dry run.
type PointsImportResult struct {
	DryRun    bool
	Committed bool
	TotalRows int
	Changed   int // customers whose balance moves
	Unchanged int
	Points    int64 // sum of the correction rows, signed
	Errors    []PointsImportError
}

// ResetResult is what a reset did.
type ResetResult struct {
	Customers     int   // balances set to zero
	PointsRemoved int64 // sum of the balances before (negative balances count as negative)
}

// Member is a customer with points.
type Member struct {
	CustomerID     uuid.UUID
	Name           string
	Phone          *string
	Points         int64
	LifetimePoints int64
	Tier           *Tier
	UpdatedAt      time.Time
	Active         bool // false: earns nothing and cannot redeem
}

// LedgerEntry is one row of the points history.
type LedgerEntry struct {
	ID        uuid.UUID
	Kind      string // earn, redeem, reverse_earn, restore_redeem, adjust
	Points    int32
	OrderID   *uuid.UUID
	RefundID  *uuid.UUID
	Note      *string
	CreatedAt time.Time
}

// MemberDetail is a member with a page of the history, newest first. NextBefore is the created_at to ask the next page with.
type MemberDetail struct {
	Member     Member
	Entries    []LedgerEntry
	NextBefore *time.Time
}

// Actor is who changes something in the admin.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Service is the admin side of the module. Every method answers ErrNotActive when the module is off.
type Service interface {
	GetSettings(ctx context.Context, businessID uuid.UUID) (Settings, error)
	SaveSettings(ctx context.Context, businessID uuid.UUID, in Settings, by Actor) (Settings, error)
	ListTiers(ctx context.Context, businessID uuid.UUID) ([]Tier, error)
	CreateTier(ctx context.Context, businessID, id uuid.UUID, in TierInput, by Actor) (Tier, error)
	UpdateTier(ctx context.Context, businessID, id uuid.UUID, in TierInput, by Actor) (Tier, error)
	ListPromos(ctx context.Context, businessID uuid.UUID) ([]Promo, error)
	CreatePromo(ctx context.Context, businessID, id uuid.UUID, in PromoInput, by Actor) (Promo, error)
	UpdatePromo(ctx context.Context, businessID, id uuid.UUID, in PromoInput, by Actor) (Promo, error)
	ListMembers(ctx context.Context, businessID uuid.UUID, q string, limit int) ([]Member, error)
	Member(ctx context.Context, businessID, customerID uuid.UUID, before *time.Time, limit int) (MemberDetail, error)
	// Adjust adds (or, negative, takes) points by hand with a note; the balance may not go below zero by it.
	Adjust(ctx context.Context, businessID, customerID, id uuid.UUID, points int32, note string, by Actor) (Member, error)

	// Advanced loyalty (PAR-12).
	ListPointRules(ctx context.Context, businessID uuid.UUID) ([]PointRule, error)
	CreatePointRule(ctx context.Context, businessID, id uuid.UUID, in PointRuleCreate, by Actor) (PointRule, error)
	UpdatePointRule(ctx context.Context, businessID, id uuid.UUID, in PointRuleInput, by Actor) (PointRule, error)
	ListRewards(ctx context.Context, businessID uuid.UUID) ([]Reward, error)
	CreateReward(ctx context.Context, businessID, id uuid.UUID, in RewardInput, by Actor) (Reward, error)
	UpdateReward(ctx context.Context, businessID, id uuid.UUID, in RewardInput, by Actor) (Reward, error)
	// ImportPoints sets or adds points from a file as correction rows. Never overwrites: every change is a new row.
	ImportPoints(ctx context.Context, businessID uuid.UUID, in PointsImportRequest, by Actor) (PointsImportResult, error)
	// ResetPoints zeroes balances with one correction row each (note required). id is the client's batch id: sent
	// again it changes nothing. customerIDs empty means every customer with a balance. History stays.
	ResetPoints(ctx context.Context, businessID, id uuid.UUID, customerIDs []uuid.UUID, note string, by Actor) (ResetResult, error)
	// ImportPromos reads a promo file (PAR-23): same name changes the promo, a new name makes one.
	ImportPromos(ctx context.Context, businessID uuid.UUID, in PromosImportRequest, by Actor) (PromosImportResult, error)
	// ExportPromos is the active promos as a table an import reads back.
	ExportPromos(ctx context.Context, businessID uuid.UUID) (PromosExport, error)
	// SetMembersActive switches customers on or off (at most MaxStatusBatch at once); returns how many changed.
	SetMembersActive(ctx context.Context, businessID uuid.UUID, customerIDs []uuid.UUID, active bool, by Actor) (int, error)
}

// MaxStatusBatch is the most customers one SetMembersActive call takes.
const MaxStatusBatch = 1000

// MaxImportRows is the most data rows of a points file.
const MaxImportRows = 5000

// ReportQuery is a range of local days (business time zone) for the loyalty reports (PAR-08).
type ReportQuery struct {
	From, To string // YYYY-MM-DD, both included
	// Outlets limits the promo report to orders of these outlets; nil adds up every outlet. Points have
	// no outlet, so the points report ignores it (the HTTP layer only serves it for all-outlet callers).
	Outlets []uuid.UUID
}

// PointsMemberRow is one customer's points in the range, signed: Redeemed and Reversed are negative.
// Net is their sum; Balance is what the customer holds now.
type PointsMemberRow struct {
	CustomerID                                     uuid.UUID
	Name                                           string
	Phone                                          *string
	Earned, Redeemed, Reversed, Restored, Adjusted int64
	Net, Balance                                   int64
}

// PointsReport is "Laporan poin". The totals are over every customer with a ledger row in the range
// (Members lists the same customers). Outstanding is what customers hold now, worth OutstandingValue
// rupiah at the redeem value of the program.
type PointsReport struct {
	From, To, Timezone                             string
	Earned, Redeemed, Reversed, Restored, Adjusted int64
	Net                                            int64
	OutstandingPoints, OutstandingMembers          int64
	OutstandingValue                               int64
	Members                                        []PointsMemberRow
}

// PromoUsageRow is one promo: orders that carry its discount, the discount given, and the value of those
// orders (an order with two promos is in both rows). PromoID is nil for a reason that names no promo.
type PromoUsageRow struct {
	PromoID    *uuid.UUID
	Name       string
	Archived   bool
	OrderCount int64
	Discount   int64
	Sales      int64
}

// PromoUsageReport is "Pemakaian promo". Totals count every order once.
type PromoUsageReport struct {
	From, To, Timezone string
	Promos             []PromoUsageRow
	Totals             PromoUsageRow
}

// Reports reads the loyalty reports. Every method answers ErrNotActive when the module is off. A bad
// date, from after to, or a range over 366 days is a 400 problem.
type Reports interface {
	PointsReport(ctx context.Context, businessID uuid.UUID, q ReportQuery) (PointsReport, error)
	PromoUsage(ctx context.Context, businessID uuid.UUID, q ReportQuery) (PromoUsageReport, error)
}

// PointsTemplateHeaders are the headers of the template file of the points import.
var PointsTemplateHeaders = []string{"nomor HP", "nama", "poin", "catatan"}
