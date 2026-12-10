import type { Schemas } from "@pos/contracts";

// Typed payloads of the sales mutations the cashier writes to the outbox. Shapes come from
// docs/architecture/openapi.yaml (generated into @pos/contracts); rules are in docs/specs/sales.md
// and docs/specs/payments.md. Totals in a payload are a claim: compute them with
// `computeOrder` / `settlePayments` from @pos/contracts, the server recomputes with the same vectors.

/** Payload of `order.complete`: the paid order, its active lines, its discounts and its payments. */
export type OrderCompletePayload = Schemas["OrderCompletePayload"];
export type OrderCompleteOrder = Schemas["OrderCompleteOrder"];
export type OrderCompleteLine = Schemas["OrderCompleteLine"];
/** One discount: on a line (`order_line_id`) or on the order (null). At most one per line and one per order. */
export type OrderDiscountIn = Schemas["OrderDiscountIn"];
/** One payment. Cash carries `tendered` and `change_due`; other methods carry neither (no change). */
export type OrderCompletePayment = Schemas["OrderCompletePayment"];
/** Sync entity `payment_method`: an enabled method of the business, shown on the pay screen by `sort`. */
export type DevicePaymentMethod = Schemas["DevicePaymentMethod"];

/** Sync entity `discount_preset`: an enabled ready-made discount; the cashier dialog pre-fills a normal discount from it (PAR-02). */
export type DeviceDiscountPreset = Schemas["DeviceDiscountPreset"];

/** Sync entity name of the ready-made discounts a device downloads. */
export const DISCOUNT_PRESET_ENTITY = "discount_preset";

/** Sync entity name of the payment methods a device downloads. */
export const PAYMENT_METHOD_ENTITY = "payment_method";

/** The permission an approval for a discount above the giver's limit names (CORE-07, CORE-12). */
export const DISCOUNT_PERMISSION = "order.discount";

/**
 * Codes `order.complete` may answer with (docs/specs/sales.md). needs_review: stored and shown to
 * the owner; rejected: nothing stored, the device keeps the sale in its review list.
 */
export const ORDER_COMPLETE_REVIEW_CODES = [
  "total_mismatch",
  "payment_short",
  "payment_over",
  "actor_disabled",
  "actor_outlet",
  "actor_permission",
  "discount_unapproved",
  "discount_no_reason",
  "approver_changed",
  "discount_unverified",
  "fee_flag_mismatch",
  "method_disabled",
  "creator_unknown",
  "number_conflict",
  "number_foreign",
  "cash_inconsistent",
] as const;
