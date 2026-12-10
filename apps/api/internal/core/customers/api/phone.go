package api

import (
	"context"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Problem codes of moving a phone number between customers (CORE-30). Never rename one.
var (
	ErrPhoneMissing         = apperr.New(apperr.KindUnprocessable, "customer_phone_missing", "Pelanggan sumber tidak punya nomor HP")
	ErrPhoneConflictChanged = apperr.New(apperr.KindConflict, "customer_phone_conflict_changed", "Bentrok nomor HP sudah berubah, muat ulang")
)

// PhoneTaker moves a phone number from one customer to another in one transaction: the decision of
// a phone conflict "give the number to this customer" (POST /customers/{id}/phone/take).
type PhoneTaker interface {
	// TakePhone clears the phone of from and sets it on id, clears id's phone_conflict, and writes
	// change_log for both and audit entries (without the number) in the same transaction.
	TakePhone(ctx context.Context, businessID, id, from uuid.UUID, by Actor) (Customer, error)
}
