package customers

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/customers/api"
	"pos/api/internal/core/customers/store"
	"pos/api/internal/platform/apperr"
)

// Audit actions of a phone move (CORE-30). The number itself is never in the entry.
const (
	AuditPhoneTaken = "customer.phone_taken"
	AuditPhoneGiven = "customer.phone_given"
)

var _ api.PhoneTaker = (*Service)(nil)

// TakePhone implements api.PhoneTaker. Both rows are locked in id order so two opposite moves
// cannot deadlock; the source is cleared before the target is set, so the unique phone index never
// sees the number twice.
func (s *Service) TakePhone(ctx context.Context, businessID, id, from uuid.UUID, by api.Actor) (api.Customer, error) {
	if id == from {
		return api.Customer{}, apperr.ErrValidation.WithField("from_customer_id", "same_customer", "Pelanggan sumber sama dengan pelanggan ini")
	}
	var out api.Customer
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		first, second := id, from
		if second.String() < first.String() {
			first, second = second, first
		}
		rows := map[uuid.UUID]store.LockCustomerRow{}
		for _, cid := range []uuid.UUID{first, second} {
			r, err := q.LockCustomer(ctx, store.LockCustomerParams{BusinessID: businessID, ID: cid})
			if errors.Is(err, pgx.ErrNoRows) {
				return api.ErrCustomerNotFound.WithDetail("Pelanggan %s tidak ditemukan.", cid)
			}
			if err != nil {
				return fmt.Errorf("lock customer %s: %w", cid, err)
			}
			rows[cid] = r
		}
		src, dst := rows[from], rows[id]
		if !src.Phone.Valid || src.Phone.String == "" {
			return api.ErrPhoneMissing
		}
		if dst.PhoneConflict.Valid && dst.PhoneConflict.String != src.Phone.String {
			return api.ErrPhoneConflictChanged
		}
		now := s.now().UTC()

		srcTimes := readFieldTimes(src.FieldAt)
		srcTimes["phone"] = now
		if err := q.UpdateCustomer(ctx, store.UpdateCustomerParams{
			Name: src.Name, Phone: pgtype.Text{}, Note: src.Note, ReceivableLimit: src.ReceivableLimit,
			PhoneConflict: src.PhoneConflict, FieldAt: srcTimes.json(), ArchivedAt: src.ArchivedAt, BusinessID: businessID, ID: from,
		}); err != nil {
			return fmt.Errorf("clear phone of %s: %w", from, err)
		}
		dstTimes := readFieldTimes(dst.FieldAt)
		dstTimes["phone"] = now
		if err := q.UpdateCustomer(ctx, store.UpdateCustomerParams{
			Name: dst.Name, Phone: src.Phone, Note: dst.Note, ReceivableLimit: dst.ReceivableLimit,
			PhoneConflict: pgtype.Text{}, FieldAt: dstTimes.json(), ArchivedAt: dst.ArchivedAt, BusinessID: businessID, ID: id,
		}); err != nil {
			return fmt.Errorf("set phone of %s: %w", id, err)
		}
		if err := s.audit(ctx, q, businessID, by, AuditPhoneGiven, "customer", from, map[string]any{"to_customer_id": id}); err != nil {
			return err
		}
		if err := s.audit(ctx, q, businessID, by, AuditPhoneTaken, "customer", id, map[string]any{"from_customer_id": from}); err != nil {
			return err
		}
		for _, cid := range []uuid.UUID{from, id} {
			if err := api.Changed(ctx, tx, businessID, api.EntityCustomer, cid, "upsert"); err != nil {
				return err
			}
		}
		var err error
		out, err = getCustomer(ctx, q, businessID, id)
		return err
	})
	return out, err
}
