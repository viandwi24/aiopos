package api

// Rejections of a QRIS payment in order.complete and order.add_payment (CORE-17,
// docs/specs/payments.md). The money must be one the server saw arrive.
const (
	// RejectQRISIntent: no intent_id, an unknown intent, one not captured, or a different amount.
	RejectQRISIntent = "qris_intent_invalid"
	// RejectQRISIntentUsed: the intent pays another payment or the owner settled it as an orphan.
	RejectQRISIntentUsed = "qris_intent_used"
)
