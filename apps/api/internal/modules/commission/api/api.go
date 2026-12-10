// Package api is the public surface of the module staff.commission (PAR-09, docs/specs/modules/
// staff-commission.md): what the HTTP layer may call. Everything else stays internal
// (module-system.md section 5).
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Key is the module key in business_modules and in the frontend registry.
const Key = "staff.commission"

// BP is 100% in basis points.
const BP = 10000

// Rule scopes.
const (
	ScopeAll      = "all"
	ScopeCategory = "category"
	ScopeProduct  = "product"
)

// Limits.
const (
	MaxRangeDays = 366
	MaxEntries   = 2000
	MaxNameLen   = 80
)

// Problems of the admin API (api-conventions.md section 3).
var (
	ErrNotActive     = apperr.New(apperr.KindConflict, "module_not_active", "Modul belum aktif")
	ErrNotFound      = apperr.New(apperr.KindNotFound, "commission_not_found", "Data komisi tidak ditemukan")
	ErrInvalid       = apperr.New(apperr.KindUnprocessable, "commission_invalid", "Isian komisi tidak valid")
	ErrNameTaken     = apperr.New(apperr.KindConflict, "commission_name_taken", "Sudah ada grup komisi aktif dengan nama itu")
	ErrMemberOverlap = apperr.New(apperr.KindConflict, "commission_member_overlap", "Staf itu sudah punya grup komisi pada tanggal tersebut")
)

// Actor is who changes the configuration, for the audit log.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Group is a commission group with its default rate.
type Group struct {
	ID          uuid.UUID
	Name        string
	RateBP      int32
	Archived    bool
	MemberCount int64
	RuleCount   int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Rule is one rate of a group.
type Rule struct {
	ID         uuid.UUID
	GroupID    uuid.UUID
	Scope      string
	TargetID   *uuid.UUID
	TargetName *string
	RateBP     int32
}

// GroupDetail is a group with its rules.
type GroupDetail struct {
	Group Group
	Rules []Rule
	Tiers []Tier
}

// GroupInput creates a group; ID is optional (a client UUID).
type GroupInput struct {
	ID     uuid.UUID
	Name   string
	RateBP int32
}

// GroupUpdate replaces name, default rate and archive state.
type GroupUpdate struct {
	Name     string
	RateBP   int32
	Archived bool
}

// RuleInput sets the rate of a scope and target.
type RuleInput struct {
	Scope    string
	TargetID *uuid.UUID
	RateBP   int32
}

// Member puts a staff member in a group for a range of local dates (inclusive; ValidTo "" = open ended).
type Member struct {
	ID           uuid.UUID
	MembershipID uuid.UUID
	StaffName    string
	StaffRole    string
	StaffActive  bool
	GroupID      uuid.UUID
	GroupName    string
	ValidFrom    string
	ValidTo      string
}

// MemberInput creates or replaces a membership of a group; ID is optional.
type MemberInput struct {
	ID           uuid.UUID
	MembershipID uuid.UUID
	GroupID      uuid.UUID
	ValidFrom    string
	ValidTo      string
}

// ReportRow is one staff member over a period. Amounts are rupiah; refunds are negative.
type ReportRow struct {
	MembershipID uuid.UUID
	StaffName    string
	StaffRole    string
	OrderCount   int64
	SalesBase    int64
	RefundBase   int64
	Earned       int64
	TakenBack    int64
	Commission   int64
}

// Totals is the sum of the rows.
type Totals struct {
	OrderCount int64
	SalesBase  int64
	RefundBase int64
	Earned     int64
	TakenBack  int64
	Commission int64
}

// Entry is one ledger row, for the detail view and the export.
type Entry struct {
	ID           uuid.UUID
	Date         string
	OccurredAt   time.Time
	MembershipID uuid.UUID
	StaffName    string
	OrderID      uuid.UUID
	OrderNumber  string
	Kind         string // sale | refund
	ProductName  string
	BaseAmount   int64
	RateBP       int32
	Amount       int64
}

// Report is the commission of a period.
type Report struct {
	From             string
	To               string
	Timezone         string
	Rows             []ReportRow
	Totals           Totals
	Entries          []Entry
	EntriesTruncated bool
}

// ReportQuery asks for a report. Outlets is auth.OutletScope.Filter: nil = every outlet, empty = none.
type ReportQuery struct {
	From, To     string // YYYY-MM-DD, local dates, inclusive
	MembershipID *uuid.UUID
	Outlets      []uuid.UUID
	Detail       bool
}

// File is an exported report.
type File struct {
	Data        []byte
	ContentType string
	FileName    string
}

// Service is the admin side of the module. Every method returns ErrNotActive while the module is off.
type Service interface {
	Advanced
	ListGroups(ctx context.Context, businessID uuid.UUID, withArchived bool) ([]Group, error)
	GetGroup(ctx context.Context, businessID, id uuid.UUID) (GroupDetail, error)
	CreateGroup(ctx context.Context, businessID uuid.UUID, by Actor, in GroupInput) (GroupDetail, error)
	UpdateGroup(ctx context.Context, businessID uuid.UUID, by Actor, id uuid.UUID, in GroupUpdate) (GroupDetail, error)
	PutRule(ctx context.Context, businessID uuid.UUID, by Actor, groupID uuid.UUID, in RuleInput) (Rule, error)
	DeleteRule(ctx context.Context, businessID uuid.UUID, by Actor, groupID, ruleID uuid.UUID) error
	ListMembers(ctx context.Context, businessID uuid.UUID, groupID *uuid.UUID) ([]Member, error)
	CreateMember(ctx context.Context, businessID uuid.UUID, by Actor, in MemberInput) (Member, error)
	UpdateMember(ctx context.Context, businessID uuid.UUID, by Actor, id uuid.UUID, in MemberInput) (Member, error)
	DeleteMember(ctx context.Context, businessID uuid.UUID, by Actor, id uuid.UUID) error
	Report(ctx context.Context, businessID uuid.UUID, q ReportQuery) (Report, error)
	Export(ctx context.Context, businessID uuid.UUID, q ReportQuery, format string) (File, error)
}

// ActorOf builds the audit actor of a caller.
func ActorOf(p auth.Principal) Actor {
	return Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil},
	}
}
