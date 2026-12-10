package api

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Outlet is an outlet as the pairing and outlet settings screens need it.
type Outlet struct {
	ID         uuid.UUID
	Name       string
	Code       string
	Address    *string
	Phone      *string
	ArchivedAt *time.Time // nil while active
}

// OutletService lists the outlets a pairing code can be made for.
type OutletService interface {
	// ListOutlets returns the outlets the caller (the principal in ctx) may work in, by code: the
	// active ones, and the archived ones too when includeArchived.
	ListOutlets(ctx context.Context, includeArchived bool) ([]Outlet, error)
}
