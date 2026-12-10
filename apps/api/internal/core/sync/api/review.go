package api

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Summary is what the server keeps of a rejected or flagged mutation so the owner can recognise it
// (US-143): ids to link to, the receipt number, amounts in rupiah, counts and reason codes taken
// from the payload. Never names, notes, phone numbers or tokens. Empty fields were not in the payload.
type Summary struct {
	ActorID     uuid.UUID  `json:"actor_id,omitempty"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	OrderID     *uuid.UUID `json:"order_id,omitempty"`
	OrderNumber string     `json:"order_number,omitempty"`
	ShiftID     *uuid.UUID `json:"shift_id,omitempty"`
	RefundID    *uuid.UUID `json:"refund_id,omitempty"`
	CustomerID  *uuid.UUID `json:"customer_id,omitempty"`
	VariantID   *uuid.UUID `json:"variant_id,omitempty"`
	EntityID    *uuid.UUID `json:"entity_id,omitempty"`
	Total       *int64     `json:"total,omitempty"`
	Paid        *int64     `json:"paid,omitempty"`
	Lines       *int       `json:"lines,omitempty"`
	Payments    *int       `json:"payments,omitempty"`
	Methods     []string   `json:"methods,omitempty"`
	Reason      string     `json:"reason,omitempty"`
	QtyDelta    string     `json:"qty_delta,omitempty"`
}

// Review states and kinds.
const (
	ReviewOpen     = "open"
	ReviewResolved = "resolved"

	// KindHeld is a mutation of a revoked device that waits for accept or reject
	// (devices held-mutations/resolve), not for an acknowledgement.
	KindHeld = "held"
)

// Review is one mutation the server answered rejected or needs_review, as the owner sees it.
type Review struct {
	MutationID uuid.UUID
	Type       string
	Result     string // rejected or needs_review (held mutations are needs_review until decided)
	Code       string
	Held       bool // from a revoked device; while Status is open it is decided through ResolveHeld
	DeviceID   uuid.UUID
	DeviceCode string
	DeviceName string
	OutletID   uuid.UUID
	DeviceSeq  int64
	ReceivedAt time.Time
	ActorName  string // display name of Summary.ActorID, empty when unknown
	Summary    *Summary
	Status     string // open or resolved
	ResolvedAt *time.Time
	ResolvedBy *uuid.UUID
	// ResolverName is the display name of ResolvedBy.
	ResolverName string
	Note         string
}

// ReviewFilter narrows the list. Outlets nil means every outlet of the business (the caller has
// already applied the outlet scope); an empty, non-nil list means none.
type ReviewFilter struct {
	Outlets  []uuid.UUID
	DeviceID *uuid.UUID
	Code     string
	Result   string     // rejected, needs_review or empty for both
	Status   string     // open, resolved or empty for both
	From, To *time.Time // local days of the business (only the date counts), both included
	After    *uuid.UUID // cursor: the mutation id of the last row of the previous page
	Limit    int
}

// Review list pages.
const (
	DefaultReviewPage = 50
	MaxReviewPage     = 200
	MaxReviewNote     = 500
)

// ReviewPage is one page, newest first, and how many open items the business has in the outlets of
// the filter (for the badge).
type ReviewPage struct {
	Items      []Review
	NextCursor *uuid.UUID
	OpenCount  int
}

// Reviews is the owner's side of rejected and flagged mutations (US-143). core/devices calls it
// after it has checked the caller's right and outlet scope.
type Reviews interface {
	ListReviews(ctx context.Context, businessID uuid.UUID, f ReviewFilter) (ReviewPage, error)
	// GetReview returns one review, or a not-found error. outlets as in ReviewFilter.
	GetReview(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, id uuid.UUID) (Review, error)
	// ResolveReview marks the review handled with an optional note and writes the audit entry in
	// the same transaction. Resolving again answers the stored resolution unchanged (changed false).
	// A held mutation still waiting for accept or reject is a conflict (held_needs_decision).
	ResolveReview(ctx context.Context, businessID uuid.UUID, outlets []uuid.UUID, id uuid.UUID, note string, by, user uuid.UUID) (r Review, changed bool, err error)
}
