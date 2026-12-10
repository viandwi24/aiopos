package api

// Void (CORE-23) and refund (CORE-24) pushed by the cashier (docs/specs/sales.md "Batal:
// order.void" and "Refund: refund.create"). Codes are a contract with the devices: never rename one.

const (
	// MutationOrderVoid voids an unpaid (open) order, or some of its lines when line_ids is given.
	MutationOrderVoid = "order.void"
	// MutationRefundCreate gives money back for a paid order, partly or fully.
	MutationRefundCreate = "refund.create"
)

// Void reasons (CORE-23 rule 2-3). "other" needs a note. Fixed in code for now (docs/PROJECT.md,
// assumptions); the device shows them in this order.
const (
	VoidReasonCustomerCancelled = "customer_cancelled" // pelanggan batal
	VoidReasonWrongInput        = "wrong_input"        // salah input
	VoidReasonOutOfStock        = "out_of_stock"       // barang habis
	VoidReasonOther             = "other"              // lainnya, wajib keterangan
)

// VoidReasons is every void reason, in the order the device shows them.
var VoidReasons = []string{VoidReasonCustomerCancelled, VoidReasonWrongInput, VoidReasonOutOfStock, VoidReasonOther}

// Refund reasons (CORE-24 rule 2), the values of refunds.reason_code. "other" needs a note.
const (
	RefundReasonReturned   = "returned"    // barang dikembalikan
	RefundReasonWrongOrder = "wrong_order" // salah pesanan
	RefundReasonOverpaid   = "overpaid"    // kelebihan bayar
	RefundReasonOther      = "other"       // lainnya, wajib keterangan
)

// RefundReasons is every refund reason, in the order the device shows them.
var RefundReasons = []string{RefundReasonReturned, RefundReasonWrongOrder, RefundReasonOverpaid, RefundReasonOther}

// Rejections of order.void and refund.create, besides RejectInvalidPayload, RejectWrongBusiness,
// RejectUnknownActor and the approval codes of core/staff/api (approval_required, approver_invalid,
// approval_mismatch, approval_reused).
const (
	RejectUnknownOrder     = "unknown_order"      // no such order in this business (not synced yet, or a wrong id)
	RejectUnknownLine      = "unknown_line"       // a line that is not an active line of the order
	RejectOrderPaid        = "order_paid"         // void of an order that is paid: refund it instead (rule 4)
	RejectOrderHasPayments = "order_has_payments" // void of an open order that already took money
	RejectOrderNotOpen     = "order_not_open"     // line void on an order that is voided
	RejectVoidBelowPaid    = "void_below_paid"    // line void that takes an open bill below its part payments
	RejectOrderNotPaid     = "order_not_paid"     // refund of an order that is open or voided
	RejectOrderRefunded    = "order_refunded"     // refund of an order that is refunded entirely
	RejectRefundIDTaken    = "refund_id_taken"    // the refund id belongs to another order (or business)
	RejectRefundQty        = "refund_exceeds_qty" // more of a line than is left to refund
	RejectRefundOverPaid   = "refund_exceeds_paid"
	RejectNothingToRefund  = "nothing_to_refund" // the refund gives back Rp0 or less
	RejectNoShift          = "no_shift"          // cash back without the open shift of the device
	RejectUnknownShift     = "unknown_shift"     // shift_id is not a shift of this device
	RejectShiftClosed      = "shift_closed"      // cash back into a drawer whose shift is closed
)

// needs_review codes of refund.create (stored, shown to the owner), besides ReviewActorDisabled,
// ReviewActorOutlet and ReviewApproverChanged.
const (
	// ReviewRefundTotalMismatch: the device's refund total differs from the server's (money.Refund).
	ReviewRefundTotalMismatch = "total_mismatch"
	// ReviewRefundPaymentMismatch: the money handed back (sum of payments) is not the server's total.
	ReviewRefundPaymentMismatch = "payment_mismatch"
)
