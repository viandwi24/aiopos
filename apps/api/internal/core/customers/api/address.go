package api

import (
	"context"

	"github.com/google/uuid"
)

// MaxAddressLen is the longest customer address, in characters.
const MaxAddressLen = 300

// AddressSetter sets the free-text address of a customer (PUT /customers/{id}/address, PAR-19).
type AddressSetter interface {
	// SetAddress replaces the address (empty clears it). change_log for the customer and an audit entry
	// (without the address text) are written in the same transaction.
	SetAddress(ctx context.Context, businessID, id uuid.UUID, address string, by Actor) (Customer, error)
}
