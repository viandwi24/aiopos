import type { Schemas } from "@pos/contracts";

// Typed payloads of the void and refund mutations the cashier writes to the outbox (CORE-23,
// CORE-24). Shapes come from docs/architecture/openapi.yaml (generated into @pos/contracts); rules
// are in docs/specs/sales.md ("Batal: order.void", "Refund: refund.create"). Compute a refund with
// `refundOrder` (and the default split with `splitRefund`) from @pos/contracts: the server
// recomputes with the same vectors.

/** Payload of `order.void`: a whole open order (no `line_ids`) or some of its lines. */
export type OrderVoidPayload = Schemas["OrderVoidPayload"];
/** Payload of `refund.create`: the refund, the lines and quantities given back, where the money went. */
export type RefundCreatePayload = Schemas["RefundCreatePayload"];
export type RefundCreateRefund = Schemas["RefundCreateRefund"];
export type RefundCreateLine = Schemas["RefundCreateLine"];
export type RefundCreatePayment = Schemas["RefundCreatePayment"];

/** Void reasons in display order; `other` needs `reason_note`. */
export const VOID_REASONS = ["customer_cancelled", "wrong_input", "out_of_stock", "other"] as const;
/** Refund reasons in display order (CORE-24 rule 2); `other` needs `reason_note`. */
export const REFUND_REASONS = ["returned", "wrong_order", "overpaid", "other"] as const;

/**
 * The permissions a supervisor approval names for these mutations (CORE-07). `target_id` is the
 * order id for a void (whole or lines) and the refund id for a refund.
 */
export const VOID_ORDER_PERMISSION = "order.void";
export const VOID_LINE_PERMISSION = "order.line.void";
export const REFUND_PERMISSION = "order.refund";

/** Codes `order.void` may be rejected with (nothing stored). */
export const ORDER_VOID_REJECT_CODES = [
  "invalid_payload",
  "wrong_scope",
  "unknown_actor",
  "unknown_order",
  "unknown_line",
  "order_paid",
  "order_has_payments",
  "order_not_open",
  "void_below_paid",
  "approval_required",
  "approver_invalid",
  "approval_mismatch",
  "approval_reused",
] as const;

/** Codes `refund.create` may be rejected with (nothing stored, the device keeps it for review). */
export const REFUND_REJECT_CODES = [
  "invalid_payload",
  "invalid_quantity",
  "wrong_scope",
  "unknown_actor",
  "unknown_order",
  "unknown_line",
  "order_not_paid",
  "order_refunded",
  "refund_id_taken",
  "line_id_taken",
  "payment_id_taken",
  "refund_exceeds_qty",
  "refund_exceeds_paid",
  "nothing_to_refund",
  "unsupported_payment",
  "no_shift",
  "unknown_shift",
  "shift_closed",
  "approval_required",
  "approver_invalid",
  "approval_mismatch",
  "approval_reused",
] as const;

/** needs_review codes of `refund.create` (stored and counted, shown to the owner); first one answers. */
export const REFUND_REVIEW_CODES = [
  "actor_disabled",
  "actor_outlet",
  "approver_changed",
  "method_disabled",
  "total_mismatch",
  "payment_mismatch",
] as const;
