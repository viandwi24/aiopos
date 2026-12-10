// Package api is the public surface of the customers domain: customers (CORE-30) and kasbon, the
// receivables of customers (CORE-20), docs/specs/customers.md. HTTP handlers, core/sync and
// core/sales see only this package. Codes are a contract with the devices and the admin: never
// rename one.
package api

import (
	"context"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
)

// Sync entities and mutations (docs/architecture/offline-sync.md).
const (
	// EntityCustomer is a customer as a tablet keeps it (business scope, archived ones as archive).
	EntityCustomer = "customer"
	// EntityReceivable is an open kasbon (business scope: a customer may repay at any outlet). A
	// receivable that is paid or written off arrives as archive.
	EntityReceivable = "receivable"
	// MutationCustomerUpsert creates a customer from the cashier, or changes one.
	MutationCustomerUpsert = "customer.upsert"
	// MutationReceivablePayment records repayments of kasbon taken at the cashier.
	MutationReceivablePayment = "receivable.payment"
)

// Limits.
const (
	MaxNameLen      = 100
	MaxNoteLen      = 500
	MaxReasonLen    = 200
	MaxReferenceLen = 100
	MaxRepayments   = 20            // payments in one receivable.payment
	MaxMoney        = 2_000_000_000 // rupiah, as one sale
	// MaxDeviceCustomers is how many customers a tablet keeps offline (offline-sync.md section 2);
	// above it the cashier searches online. The snapshot stops there.
	MaxDeviceCustomers = 20_000
	DefaultPage        = 50
	MaxPage            = 200
)

// Codes of a rejected mutation (unprocessable): nothing was written.
const (
	RejectInvalidPayload    = "invalid_payload"
	RejectUnknownActor      = "unknown_actor"
	RejectWrongScope        = "wrong_scope"
	RejectCustomerIDTaken   = "customer_id_taken"   // the id belongs to another business
	RejectUnknownReceivable = "unknown_receivable"  // receivable.payment names a kasbon the server does not have
	RejectUnsupportedPay    = "unsupported_payment" // not a cash or manual method of the business
	RejectPaymentIDTaken    = "payment_id_taken"
	// order.complete with kasbon (docs/specs/sales.md).
	RejectCustomerRequired  = "customer_required"     // a kasbon payment without order.customer_id
	RejectUnknownCustomer   = "unknown_customer"      // a kasbon for a customer the server does not have
	RejectDueDateRequired   = "due_date_required"     // a kasbon payment without a valid due_date
	RejectReceivableTaken   = "receivable_id_taken"   // the kasbon id (= payment id) is used, or the sale has one
	RejectTooManyReceivable = "receivable_multiple"   // more than one kasbon payment in a sale
	RejectCustomerArchived  = "customer_archived"     // a kasbon for a customer that was archived
	RejectReceivableOver    = "receivable_over_total" // the kasbon is larger than the order total
)

// Codes of needs_review: stored, and shown to the owner.
const (
	ReviewPhoneTaken       = "phone_taken"           // the phone belongs to another customer; kept in phone_conflict
	ReviewActorDisabled    = "actor_disabled"        // the cashier was disabled before the mutation arrived
	ReviewActorPermission  = "actor_permission"      // the actor lacks customer.manage / receivable.create
	ReviewOverLimit        = "receivable_over_limit" // a kasbon above the customer's limit without a valid approval
	ReviewRepaymentOver    = "repayment_over"        // repaid more than was owed; the money is kept
	ReviewReceivableClosed = "receivable_closed"     // repaid a kasbon that was already paid or written off
	ReviewMethodDisabled   = "method_disabled"
	ReviewCashInconsistent = "cash_inconsistent"
	ReviewCustomerMismatch = "customer_mismatch" // the payload's customer is not the kasbon's
	ReviewCustomerUnknown  = "customer_unknown"  // a sale named a customer the server does not have (no kasbon): not linked
)

// TargetReceivable is the target_type of an approval for a kasbon above the limit (permission
// receivable.over_limit, target_id = the kasbon id).
const TargetReceivable = "receivable"

// Problem codes of the admin API.
var (
	ErrCustomerNotFound   = apperr.New(apperr.KindNotFound, "customer_not_found", "Pelanggan tidak ditemukan")
	ErrPhoneTaken         = apperr.New(apperr.KindConflict, "customer_phone_taken", "Nomor HP sudah dipakai pelanggan lain")
	ErrCustomerIDTaken    = apperr.New(apperr.KindConflict, "customer_id_taken", "ID pelanggan sudah dipakai")
	ErrLimitForbidden     = apperr.New(apperr.KindForbidden, "receivable_limit_forbidden", "Tidak boleh mengatur batas kasbon")
	ErrReceivableNotFound = apperr.New(apperr.KindNotFound, "receivable_not_found", "Kasbon tidak ditemukan")
	ErrReceivableClosed   = apperr.New(apperr.KindConflict, "receivable_closed", "Kasbon sudah lunas atau dihapusbukukan")
	ErrRepaymentTooLarge  = apperr.New(apperr.KindUnprocessable, "repayment_exceeds_outstanding", "Pelunasan melebihi sisa kasbon")
	ErrUnsupportedMethod  = apperr.New(apperr.KindUnprocessable, "unsupported_payment", "Metode bayar tidak bisa dipakai untuk pelunasan")
	ErrPaymentIDTaken     = apperr.New(apperr.KindConflict, "payment_id_taken", "ID pembayaran sudah dipakai")
)

// Customer is a customer as the admin sees it.
type Customer struct {
	ID              uuid.UUID
	Name            string
	Phone           *string
	Note            *string
	Address         *string // PAR-19: printed under the name when the business asks for it
	ReceivableLimit *int64  // nil: no limit
	PhoneConflict   *string
	MemberCardAt    *time.Time // when the current member card was issued (PAR-23); nil: none
	Outstanding     int64      // open kasbon still owed
	NextDueDate     *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	ArchivedAt      *time.Time
}

// OrderRef is a sale of a customer, newest first.
type OrderRef struct {
	ID        uuid.UUID
	Number    string
	Status    string
	Total     int64
	OutletID  uuid.UUID
	CreatedAt time.Time
	ClosedAt  *time.Time
}

// CustomerDetail is a customer with their kasbon and latest sales (CORE-30 rule 3).
type CustomerDetail struct {
	Customer
	Receivables []Receivable
	Orders      []OrderRef
}

// CustomerFilter narrows the admin list. Query matches part of the name (case-insensitive) or of
// the phone digits.
type CustomerFilter struct {
	Query           string
	WithDebt        bool
	PhoneConflicts  bool
	IncludeArchived bool
	Cursor          string
	Limit           int
}

// CustomerPage is one page; NextCursor empty on the last.
type CustomerPage struct {
	Items      []Customer
	NextCursor string
}

// CustomerInput creates a customer from the admin. ID is optional (UUIDv7 made by the client).
type CustomerInput struct {
	ID              *uuid.UUID
	Name            string
	Phone           *string
	Note            *string
	ReceivableLimit *int64
}

// CustomerPatch changes the fields that are set. A set pointer to an empty string clears phone or
// note; ClearLimit removes the limit.
type CustomerPatch struct {
	Name            *string
	Phone           *string
	Note            *string
	ReceivableLimit *int64
	ClearLimit      bool
	Restore         bool // un-archive
}

// Receivable is one kasbon.
type Receivable struct {
	ID               uuid.UUID
	CustomerID       uuid.UUID
	CustomerName     string
	OrderID          uuid.UUID
	OrderNumber      string
	OutletID         uuid.UUID
	Amount           int64
	Paid             int64
	Outstanding      int64 // amount - paid while open; 0 when paid or written off
	DueDate          time.Time
	Status           string // open, paid, written_off
	OverLimit        bool
	DaysOverdue      int // against AsOf, 0 when not overdue or not open
	CreatedAt        time.Time
	WrittenOffAmount *int64
	WrittenOffReason *string
	WrittenOffBy     *uuid.UUID
	WrittenOffAt     *time.Time
	Payments         []Repayment // only in the detail
}

// Repayment is one payment of a kasbon.
type Repayment struct {
	ID         uuid.UUID
	MethodCode string
	Amount     int64
	Tendered   *int64
	ChangeDue  *int64
	Reference  *string
	OutletID   uuid.UUID
	DeviceID   *uuid.UUID
	ShiftID    *uuid.UUID
	CreatedBy  *uuid.UUID
	CreatedAt  time.Time
}

// ReceivableFilter narrows the owner list (US-113). DueOnOrBefore with Status open is the list of
// kasbon due; Overdue is DueOnOrBefore = yesterday in the business time zone.
type ReceivableFilter struct {
	Status        string // open, paid, written_off; empty: all
	CustomerID    *uuid.UUID
	DueOnOrBefore *time.Time
	Overdue       bool
	OutletID      *uuid.UUID
	Cursor        string
	Limit         int
}

// ReceivablePage is one page of kasbon; AsOf is today in the business time zone.
type ReceivablePage struct {
	Items      []Receivable
	NextCursor string
	AsOf       time.Time
}

// RepaymentInput is a repayment recorded in the admin (no cash drawer: see the spec).
type RepaymentInput struct {
	ID         *uuid.UUID
	MethodCode string
	Amount     int64
	Reference  *string
}

// Actor is the admin member making a change.
type Actor struct {
	MembershipID uuid.UUID
	UserID       uuid.UUID
	Perms        auth.PermissionSet
	Scope        auth.OutletScope
}

// Service is the customers domain as the admin API uses it. Every change writes change_log (so
// tablets learn it) and an audit entry in the same transaction.
type Service interface {
	ListCustomers(ctx context.Context, businessID uuid.UUID, f CustomerFilter) (CustomerPage, error)
	GetCustomer(ctx context.Context, businessID, id uuid.UUID, by Actor) (CustomerDetail, error)
	CreateCustomer(ctx context.Context, businessID uuid.UUID, in CustomerInput, by Actor) (Customer, error)
	UpdateCustomer(ctx context.Context, businessID, id uuid.UUID, p CustomerPatch, by Actor) (Customer, error)
	ArchiveCustomer(ctx context.Context, businessID, id uuid.UUID, by Actor) (Customer, error)

	ListReceivables(ctx context.Context, businessID uuid.UUID, f ReceivableFilter, by Actor) (ReceivablePage, error)
	GetReceivable(ctx context.Context, businessID, id uuid.UUID, by Actor) (Receivable, error)
	// Repay records a repayment from the admin: cash or a manual method, at most the outstanding.
	Repay(ctx context.Context, businessID, id uuid.UUID, in RepaymentInput, by Actor) (Receivable, error)
	// WriteOff closes an open kasbon with a reason (receivable.write_off, the owner).
	WriteOff(ctx context.Context, businessID, id uuid.UUID, reason string, by Actor) (Receivable, error)
}
