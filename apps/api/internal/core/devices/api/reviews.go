package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	syncapi "pos/api/internal/core/sync/api"
)

// Review, ReviewPage and Summary are the sync domain's own types (US-143): devices only checks who
// may see them and passes them on.
type (
	Review     = syncapi.Review
	ReviewPage = syncapi.ReviewPage
	Summary    = syncapi.Summary
)

// ReviewQuery is the admin list filter of "Perlu ditinjau". Dates are local days of the business,
// both included.
type ReviewQuery struct {
	OutletID *uuid.UUID
	DeviceID *uuid.UUID
	Code     string
	Result   string
	Status   string
	From, To *time.Time // local days (only the date counts), both included
	Cursor   *uuid.UUID
	Limit    int
}

// ReviewService is the owner's view of rejected and flagged mutations across every device of the
// business (US-143, docs/specs/sync.md "Perlu ditinjau"). Restricted members see the devices of
// their outlets only; an item outside them is not found.
type ReviewService interface {
	ListReviews(ctx context.Context, q ReviewQuery) (ReviewPage, error)
	GetReview(ctx context.Context, id uuid.UUID) (Review, error)
	// ResolveReview marks the item handled with an optional note (audit sync.review.resolve). A
	// second call answers the first resolution. A held mutation still waiting is a 409
	// held_needs_decision: decide it with Resolve.
	ResolveReview(ctx context.Context, id uuid.UUID, note string) (Review, error)
}
