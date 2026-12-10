package devices

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"pos/api/internal/core/devices/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
)

var _ api.ReviewService = (*Service)(nil)

func (s *Service) reviews() (syncapi.Reviews, error) {
	r, ok := s.sync.(syncapi.Reviews)
	if !ok {
		return nil, fmt.Errorf("sync service %T has no reviews", s.sync)
	}
	return r, nil
}

// ListReviews implements api.ReviewService.
func (s *Service) ListReviews(ctx context.Context, q api.ReviewQuery) (api.ReviewPage, error) {
	p, err := actor(ctx)
	if err != nil {
		return api.ReviewPage{}, err
	}
	outlets, err := p.Scope.Filter(q.OutletID)
	if err != nil {
		return api.ReviewPage{}, err
	}
	switch q.Status {
	case "", syncapi.ReviewOpen, syncapi.ReviewResolved:
	default:
		return api.ReviewPage{}, apperr.ErrBadRequest.WithDetail("status harus open atau resolved.")
	}
	switch q.Result {
	case "", "rejected", "needs_review":
	default:
		return api.ReviewPage{}, apperr.ErrBadRequest.WithDetail("result harus rejected atau needs_review.")
	}
	r, err := s.reviews()
	if err != nil {
		return api.ReviewPage{}, err
	}
	return r.ListReviews(ctx, p.BusinessID, syncapi.ReviewFilter{
		Outlets: outlets, DeviceID: q.DeviceID, Code: q.Code, Result: q.Result, Status: q.Status,
		From: q.From, To: q.To, After: q.Cursor, Limit: q.Limit})
}

// GetReview implements api.ReviewService.
func (s *Service) GetReview(ctx context.Context, id uuid.UUID) (api.Review, error) {
	p, err := actor(ctx)
	if err != nil {
		return api.Review{}, err
	}
	r, err := s.reviews()
	if err != nil {
		return api.Review{}, err
	}
	return r.GetReview(ctx, p.BusinessID, p.Scope.IDs(), id)
}

// ResolveReview implements api.ReviewService.
func (s *Service) ResolveReview(ctx context.Context, id uuid.UUID, note string) (api.Review, error) {
	p, err := actor(ctx)
	if err != nil {
		return api.Review{}, err
	}
	r, err := s.reviews()
	if err != nil {
		return api.Review{}, err
	}
	v, _, err := r.ResolveReview(ctx, p.BusinessID, p.Scope.IDs(), id, note, p.MembershipID, p.UserID)
	return v, err
}
