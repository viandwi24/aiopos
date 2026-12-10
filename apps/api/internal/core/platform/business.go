package platform

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	"pos/api/internal/platform/tenant"
)

// Business is the implementation of api.Business.
type Business struct{}

var _ api.Business = Business{}

// Timezone implements api.Business.
func (Business) Timezone(ctx context.Context, tx pgx.Tx) (string, error) {
	bid, ok := tenant.BusinessID(ctx)
	if !ok {
		return "", tenant.ErrMissingBusiness
	}
	tz, err := store.New(tx).BusinessTimezone(ctx, bid)
	if err != nil {
		return "", fmt.Errorf("business timezone: %w", err)
	}
	return tz, nil
}
