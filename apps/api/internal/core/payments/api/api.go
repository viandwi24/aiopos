// Package api is the public surface of the payments domain: the payment methods a business offers
// at the till (CORE-18, docs/specs/payments.md). HTTP handlers and other domains see only this package.
package api

import (
	"context"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// EntityPaymentMethod is the change_log entity of a payment method a tablet downloads. The entity id
// is payment_methods.id; only enabled methods are served, so a disabled one arrives as archive.
const EntityPaymentMethod = "payment_method"

// Kinds of payment_methods.kind. Only manual methods are created by the owner.
const (
	KindCash       = "cash"
	KindQRIS       = "qris"
	KindManual     = "manual"
	KindReceivable = "receivable"
)

// Limits of the admin list.
const (
	MaxMethods    = 20
	MaxNameLength = 40
)

// Method is one payment method of a business as the admin sees it.
type Method struct {
	ID      uuid.UUID
	Code    string // the key payments.method_code refers to; never changes
	Name    string
	Kind    string
	Enabled bool
	Sort    int32
}

// MethodPatch changes a method: only the fields that are set.
type MethodPatch struct {
	Name    *string
	Enabled *bool
}

// Actor is the admin account making the change, for the audit log.
type Actor struct {
	MembershipID uuid.NullUUID
	UserID       uuid.NullUUID
}

// Problem codes (docs/architecture/api-conventions.md section 3). Never rename one.
var (
	ErrMethodNotFound = apperr.New(apperr.KindNotFound, "payment_method_not_found", "Metode bayar tidak ditemukan")
	ErrTooMany        = apperr.New(apperr.KindConflict, "payment_method_limit", "Metode bayar sudah terlalu banyak")
	ErrLastEnabled    = apperr.New(apperr.KindConflict, "payment_method_last_enabled", "Minimal satu metode bayar harus aktif")
	ErrOrderMismatch  = apperr.New(apperr.KindUnprocessable, "payment_method_order_mismatch", "Urutan harus memuat semua metode tepat sekali")
)

// Methods manages the payment methods of a business. Every change writes change_log (entity
// EntityPaymentMethod) and an audit entry in the same transaction, so tablets receive it on the next pull.
type Methods interface {
	// List returns every method of the business, enabled or not, in display order.
	List(ctx context.Context, businessID uuid.UUID) ([]Method, error)
	// Create adds a manual method with the owner's own name, enabled, last in the order.
	Create(ctx context.Context, businessID uuid.UUID, name string, by Actor) (Method, error)
	// Update renames, enables or disables a method. Disabling the last enabled method is refused.
	Update(ctx context.Context, businessID uuid.UUID, code string, patch MethodPatch, by Actor) (Method, error)
	// Reorder sets the display order: codes must name every method of the business exactly once.
	Reorder(ctx context.Context, businessID uuid.UUID, codes []string, by Actor) ([]Method, error)
}
