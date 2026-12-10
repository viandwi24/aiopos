// Package api is the public surface of the cash domain: the mutation types devices push for the
// drawer and the codes the server answers with (docs/specs/cash.md). Other domains and core/sync
// see only this package.
package api

// Mutation types of a push (offline-sync.md section 3).
const (
	MutationShiftOpen    = "shift.open"
	MutationShiftClose   = "shift.close"
	MutationShiftNote    = "shift.note"
	MutationCashMovement = "cash.movement"
)

// Kinds of a cash movement.
const (
	KindPayIn      = "pay_in"
	KindPayOut     = "pay_out"
	KindNoSaleOpen = "no_sale_open"
)

// Categories of a pay_in or pay_out. "lainnya" needs a note.
const (
	CategoryPurchase = "belanja"
	CategoryFloat    = "receh"
	CategoryDeposit  = "setoran"
	CategoryOther    = "lainnya"
)

// DefaultVarianceThreshold is the variance (rupiah, either direction) that needs a note when the
// business has no setting row. It equals the default of business_settings.cash_variance_note_threshold.
const DefaultVarianceThreshold = 5000

// Codes of a rejected mutation (unprocessable): nothing was written. The device keeps it in its
// "Perlu ditinjau" list.
const (
	RejectInvalidPayload   = "invalid_payload"
	RejectValidationFailed = "validation_failed" // denominations do not add up to counted_cash
	RejectWrongScope       = "wrong_scope"
	RejectUnknownActor     = "unknown_actor"
	RejectNoDrawer         = "no_drawer"      // the device has no cash drawer
	RejectShiftIDTaken     = "shift_id_taken" // the id belongs to a shift of another device or business
	RejectUnknownShift     = "unknown_shift"  // no such shift for this device
	RejectShiftClosed      = "shift_closed"   // a movement for a shift that is already closed
	RejectMovementIDTaken  = "movement_id_taken"
	RejectApprovalRequired = "approval_required" // the actor lacks the right and no supervisor approved
	RejectApproverInvalid  = "approver_invalid"  // the approver is no member, is disabled, or lacks the right
	RejectNotCloser        = "not_closer"        // shift.note from someone who did not close the shift
	RejectNoteNotRequired  = "note_not_required" // shift.note for a shift that needs none (any more)
	RejectAmountTooLarge   = "amount_too_large"
)

// Codes of needs_review: the mutation is applied and an admin looks at it.
const (
	ReviewShiftConflict   = "shift_conflict"   // another shift was open on the drawer; this one is kept, marked
	ReviewActorDisabled   = "actor_disabled"   // the actor was disabled before the mutation arrived
	ReviewActorOutlet     = "actor_outlet"     // the actor may not work in this outlet
	ReviewActorPermission = "actor_permission" // the actor lacks the right (shift.open_close, cash.pay_in)
	ReviewApproverChanged = "approver_changed" // the approver lost the right after the mutation was made
)
