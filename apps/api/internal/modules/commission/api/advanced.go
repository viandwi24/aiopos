package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// MutationLines is the push type that names the staff member who did each line of a sold order
// (offline-sync.md section 3), sent right after order.complete.
const MutationLines = "staff.commission.lines"

// Codes of a rejected staff.commission.lines (unprocessable): shown in the device's "Perlu ditinjau" list.
const (
	RejectInvalidPayload = "invalid_payload"
	RejectModuleInactive = "module_inactive"
	RejectUnknownOrder   = "unknown_order"
	RejectUnknownLine    = "unknown_line"
	RejectUnknownStaff   = "unknown_staff"
	RejectWrongScope     = "wrong_scope"
)

// Limits of the advanced part.
const (
	MaxTiers        = 10
	MaxTierBase     = 100_000_000_000 // rupiah of net sales in a month
	MaxPayoutAmount = 100_000_000_000
	MaxNoteLen      = 200
)

// ErrPayoutNotFound is a payout a take-back points at that does not exist for that staff member.
var ErrPayoutNotFound = apperr.New(apperr.KindNotFound, "commission_payout_not_found", "Pembayaran komisi tidak ditemukan")

// Tier is one monthly target of a group: when the net sales base of the month reaches MinBase the staff member
// earns a bonus of BonusRateBP on that whole base, on top of the commission of the ledger.
type Tier struct {
	MinBase     int64
	BonusRateBP int32
}

// Payable statuses of a staff member for a month.
const (
	PayNone    = "none"    // nothing earned and nothing paid
	PayUnpaid  = "unpaid"  // earned, nothing paid
	PayPartial = "partial" // paid less than earned
	PayPaid    = "paid"    // paid at least what was earned
	PayOver    = "over"    // paid more than earned
)

// PayableRow is one staff member over a month: what the ledger earned, the target bonus, and what was paid.
type PayableRow struct {
	MembershipID uuid.UUID
	StaffName    string
	StaffRole    string
	GroupID      *uuid.UUID
	GroupName    string
	NetBase      int64
	Commission   int64
	TierMinBase  *int64 // the target reached, nil when none
	BonusRateBP  int32
	Bonus        int64
	Due          int64 // Commission + Bonus
	Paid         int64
	Outstanding  int64 // Due - Paid (negative = overpaid)
	Status       string
	NextTier     *Tier // the next target above NetBase, nil when the top one is reached or there is none
}

// PayableReport is the "sudah dibayar / belum" view of a month.
type PayableReport struct {
	Month    string // YYYY-MM
	Timezone string
	Rows     []PayableRow
	Due      int64
	Paid     int64
	Outstand int64
}

// Payout is one recorded payment of commission. A correction is a row with a negative Amount that points at the
// payout it takes back.
type Payout struct {
	ID           uuid.UUID
	MembershipID uuid.UUID
	StaffName    string
	Month        string // YYYY-MM
	Amount       int64
	PaidOn       string
	Note         string
	ReversesID   *uuid.UUID
	CreatedAt    time.Time
}

// PayoutInput records a payout (Amount > 0) or takes one back (Amount < 0 with ReversesID). ID is optional.
type PayoutInput struct {
	ID           uuid.UUID
	MembershipID uuid.UUID
	Month        string
	Amount       int64
	PaidOn       string
	Note         string
	ReversesID   *uuid.UUID
}

// Advanced is the tiered targets and payouts side of the module. Every method returns ErrNotActive while the module is off.
type Advanced interface {
	// PutTiers replaces the tiers of a group (an empty list removes them).
	PutTiers(ctx context.Context, businessID uuid.UUID, by Actor, groupID uuid.UUID, tiers []Tier) ([]Tier, error)
	// Payable is the commission, bonus and payouts of every staff member for a month (YYYY-MM).
	Payable(ctx context.Context, businessID uuid.UUID, month string) (PayableReport, error)
	ListPayouts(ctx context.Context, businessID uuid.UUID, month string, membershipID *uuid.UUID) ([]Payout, error)
	RecordPayout(ctx context.Context, businessID uuid.UUID, by Actor, in PayoutInput) (Payout, error)
}
