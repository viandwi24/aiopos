package api

// Open bills (CORE-14), split bill (CORE-15) and partial payments, pushed by the cashier
// (docs/specs/sales.md "Tagihan terbuka lewat sinkron"). Codes are a contract with the devices:
// never rename one.

import (
	"context"
	"time"

	"github.com/google/uuid"

	syncapi "pos/api/internal/core/sync/api"
)

const (
	// MutationOrderSaveOpen saves an unpaid order with a label as an open bill (or adds the lines
	// the server does not have yet to it).
	MutationOrderSaveOpen = "order.save_open"
	// MutationOrderLinesChanged adds lines to an open bill, changes a line's quantity or note, or
	// renames the bill. Voiding lines is order.void with line_ids (CORE-23).
	MutationOrderLinesChanged = "order.lines_changed"
	// MutationOrderSplit splits an open bill per item into child open bills (CORE-15 rule 2).
	MutationOrderSplit = "order.split"
	// MutationOrderAddPayment records money taken for part of an open bill (bagi rata or nominal
	// bebas paid at different times, CORE-15 rule 3). The bill is closed by order.complete.
	MutationOrderAddPayment = "order.add_payment"
)

// EntityOpenOrder is the sync entity of an open bill: outlet scoped, id = orders.id. An order that
// is no longer open (paid, split, voided) arrives as archive.
const EntityOpenOrder = "open_order"

// ClaimTTL is how long a device holds an open bill after its last activity (CORE-14 rule 5).
const ClaimTTL = 2 * time.Minute

// Rejections of the open-bill mutations, besides RejectInvalidPayload, RejectWrongBusiness,
// RejectUnknownActor, RejectUnknownVariant, RejectUnknownOrder, RejectOrderNotOpen,
// RejectOrderIDForeign, RejectLineIDTaken, RejectPaymentIDTaken, RejectUnsupportedPay,
// RejectAmountTooLarge, RejectQuantityInvalid and the approval codes of core/staff/api.
const (
	// RejectInvalidSplit: the parts are not a valid per-item split (money.CheckSplit; the detail
	// names the reason: too_few_parts, empty_part, bad_line, not_all_assigned, fraction).
	RejectInvalidSplit = "invalid_split"
	// RejectOpenBillChanged: the split was made on a view of the bill that differs from the server's
	// (a line added, changed or voided on another tablet since). Pull and split again.
	RejectOpenBillChanged = "open_bill_changed"
	// RejectPartiallyPaid: a bill that already took a payment is not split per item (CORE-15 rule 5).
	RejectPartiallyPaid = "order_partially_paid"
	// RejectReasonRequired: lowering a saved line's quantity without a reason. The right needed is
	// order.line.void (approval_required when missing), like a void (CORE-23 rule 2).
	RejectReasonRequired = "reason_required"
)

// needs_review codes of the open-bill mutations (stored, shown to the owner), besides the codes of
// order.complete.
const (
	// ReviewAddedAfterPaid: lines added to a bill after it was paid moved to a new open bill with
	// the same label (offline-sync.md 5.1).
	ReviewAddedAfterPaid = "added_after_paid"
	// ReviewAddedAfterClose: the same for a bill that was split or voided.
	ReviewAddedAfterClose = "added_after_close"
	// ReviewChangeOnClosed: a quantity or note change for a bill (or line) that was paid, split or
	// voided before it arrived; nothing changed.
	ReviewChangeOnClosed = "order_closed"
	// ReviewLineVoided: a quantity or note change for a line that was voided; the void wins.
	ReviewLineVoided = "line_voided"
	// ReviewDoublePayment: a second order.complete (or add_payment) for a bill that was already
	// paid. Both payments are kept; the excess waits for a refund (offline-sync.md 5.1).
	ReviewDoublePayment = "double_payment"
	// ReviewPaidAfterClose: money taken for a bill that was split or voided meanwhile.
	ReviewPaidAfterClose = "paid_after_close"
	// ReviewOpenBillChanged: an open bill was paid as the paying tablet saw it, while another
	// tablet had changed or voided a line; the paid quantities stand.
	ReviewOpenBillChanged = "open_bill_changed"
)

// Claim is the soft hold of an open bill by one device ("sedang dibuka di K2"). Granted is false
// when another device holds it; DeviceID, DeviceCode and ExpiresAt then describe that holder.
type Claim struct {
	OrderID    uuid.UUID
	Granted    bool
	DeviceID   uuid.UUID
	DeviceCode string
	ExpiresAt  time.Time
}

// OpenOrders is the online part of open bills, served over HTTP to devices.
type OpenOrders interface {
	// Claim takes or renews the hold of an open bill for the device. A bill held by another device
	// whose hold has not expired answers Granted false. A bill that is not open (or not of the
	// device's outlet) is a not-found error.
	Claim(ctx context.Context, d syncapi.Device, orderID uuid.UUID) (Claim, error)
	// Release gives up the device's hold. Releasing a bill the device does not hold does nothing.
	Release(ctx context.Context, d syncapi.Device, orderID uuid.UUID) error
}
