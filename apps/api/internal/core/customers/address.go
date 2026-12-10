package customers

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/customers/api"
	"pos/api/internal/core/customers/store"
)

// AuditAddressSet is the audit action of an address change. The address itself is personal data and
// stays out of the entry; the entry says only whether it was set or cleared.
const AuditAddressSet = "customer.address_set"

var _ api.AddressSetter = (*Service)(nil)

// SetAddress implements api.AddressSetter.
func (s *Service) SetAddress(ctx context.Context, businessID, id uuid.UUID, address string, by api.Actor) (api.Customer, error) {
	address = strings.TrimSpace(address)
	if utf8.RuneCountInString(address) > api.MaxAddressLen {
		return api.Customer{}, badRequest("address paling panjang %d karakter.", api.MaxAddressLen)
	}
	var out api.Customer
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := getCustomer(ctx, q, businessID, id); err != nil {
			return err
		}
		if _, err := q.SetCustomerAddress(ctx, store.SetCustomerAddressParams{
			BusinessID: businessID, ID: id, Address: pgtype.Text{String: address, Valid: address != ""},
		}); err != nil {
			return fmt.Errorf("set customer address: %w", err)
		}
		if err := s.audit(ctx, q, businessID, by, AuditAddressSet, "customer", id, map[string]any{"cleared": address == ""}); err != nil {
			return err
		}
		if err := api.Changed(ctx, tx, businessID, api.EntityCustomer, id, "upsert"); err != nil {
			return err
		}
		var err error
		out, err = getCustomer(ctx, q, businessID, id)
		return err
	})
	return out, err
}
