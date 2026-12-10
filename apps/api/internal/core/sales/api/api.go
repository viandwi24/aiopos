// Package api is the public surface of the sales domain: the mutation types devices push and the
// codes the server answers with. Other domains and core/sync see only this package.
package api

// MutationOrderComplete is the push type that carries a paid order (offline-sync.md section 3).
const MutationOrderComplete = "order.complete"

// Codes of a rejected mutation (unprocessable): the sale could not be stored at all. The device
// keeps it in its "Perlu ditinjau" list; nothing was written.
const (
	RejectInvalidPayload   = "invalid_payload"
	RejectWrongBusiness    = "wrong_scope"
	RejectUnknownActor     = "unknown_actor"
	RejectUnknownVariant   = "unknown_variant"
	RejectUnsupportedPay   = "unsupported_payment"
	RejectAmountTooLarge   = "amount_too_large"
	RejectNoLines          = "no_lines"
	RejectNoPayments       = "no_payments"
	RejectOrderIDForeign   = "order_id_taken"
	RejectPaymentIDTaken   = "payment_id_taken"
	RejectLineIDTaken      = "line_id_taken"
	RejectDiscountIDTaken  = "discount_id_taken"
	RejectQuantityInvalid  = "invalid_quantity"
	RejectPaymentForeignID = "payment_wrong_order"
)

// Codes of needs_review: the sale is stored and counted, and an admin looks at it. The first
// that applies is the code of the answer; all of them are kept in the order's ext.review.
const (
	ReviewTotalMismatch      = "total_mismatch"      // the server's totals differ from the device's
	ReviewPaymentShort       = "payment_short"       // paid less than the total
	ReviewPaymentOver        = "payment_over"        // paid more than the total
	ReviewActorDisabled      = "actor_disabled"      // the cashier was disabled before the sale arrived
	ReviewActorOutlet        = "actor_outlet"        // the cashier may not work in this outlet
	ReviewActorPermission    = "actor_permission"    // the cashier lacks order.create
	ReviewCreatorUnknown     = "creator_unknown"     // created_by is no member; the cashier is recorded instead
	ReviewDiscountUnverified = "discount_unverified" // discount amounts on the lines without a discounts list (app before CORE-12)
	ReviewFeeFlagMismatch    = "fee_flag_mismatch"   // a line's fee_flag differs from its product's; the till's flag was charged
	ReviewNumberConflict     = "number_conflict"     // the receipt number belongs to another order; stored with a suffix
	ReviewNumberForeign      = "number_foreign"      // the number does not start with this outlet and device code
	ReviewCashInconsistent   = "cash_inconsistent"   // tendered minus change is not the amount
	// A discount above the limit of who gave it, without a valid supervisor approval (CORE-12 rule 3,
	// CORE-07). The discount happened; it is stored without approver and shown to the owner.
	ReviewDiscountUnapproved = "discount_unapproved"
	// A discount that needed approval came without a reason (CORE-12 rule 4).
	ReviewDiscountNoReason = "discount_no_reason"
	// The supervisor held the right when approving and no longer does (core/staff/api).
	ReviewApproverChanged = "approver_changed"
	// A payment used a method the owner has switched off since (CORE-18); the money was taken.
	ReviewMethodDisabled = "method_disabled"
)
