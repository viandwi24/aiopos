import type { Schemas } from "@pos/contracts";

// Open bills (CORE-14), split bill (CORE-15) and the "sedang dibuka" hold. Shapes come from
// docs/architecture/openapi.yaml; rules are in docs/specs/sales.md "Tagihan terbuka lewat sinkron".
// Split math (`splitItems`, `checkSplit`, `splitEqual`) lives in @pos/contracts.

/** `order.save_open`: create an open bill, or send lines the server may not have yet. */
export type OrderSaveOpenPayload = Schemas["OrderSaveOpenPayload"];
/** A new line of an open bill; the server computes its amounts. */
export type OpenOrderLineIn = Schemas["OpenOrderLineIn"];
/** `order.lines_changed`: per-line operations (add, qty, note, label), each with the device time `at`. */
export type OrderLinesChangedPayload = Schemas["OrderLinesChangedPayload"];
export type OpenOrderOp = Schemas["OpenOrderOp"];
/** `order.split`: split per item into 2-20 open child bills, each paid with `order.complete`. */
export type OrderSplitPayload = Schemas["OrderSplitPayload"];
/** `order.add_payment`: a part payment of an open bill (equal or free-amount split). */
export type OrderAddPaymentPayload = Schemas["OrderAddPaymentPayload"];
/** Sync entity `open_order`: an open bill of the device's outlet as the server holds it. */
export type OpenOrder = Schemas["OpenOrder"];
/** Answer of `POST /v1/open-orders/{order_id}/claim`. */
export type OpenOrderClaim = Schemas["OpenOrderClaim"];

/** Sync entity name of the outlet's open bills; a paid, split or voided bill arrives as archive. */
export const OPEN_ORDER_ENTITY = "open_order";

/** Renew a hold at least this often while the bill is on screen; the server keeps it 2 minutes. */
export const OPEN_ORDER_CLAIM_RENEW_MS = 60_000;

/** Server-Sent Event names of `GET /v1/stream`; every event is a signal to pull, never data. */
export const STREAM_EVENTS = ["ready", "change", "open_order.claim", "payment_intent.status", "bye"] as const;

/**
 * Rejections of the open-bill mutations (`order.save_open`, `order.lines_changed`, `order.split`,
 * `order.add_payment`; `order.void` has ORDER_VOID_REJECT_CODES): nothing stored, the device keeps
 * them in its review list. Every code the Go handlers can return is listed (openbills.test.ts).
 */
export const OPEN_BILL_REJECT_CODES = [
  "invalid_payload",
  "wrong_scope",
  "unknown_actor",
  "unknown_order",
  "unknown_line",
  "unknown_variant",
  "invalid_quantity",
  "no_lines",
  "amount_too_large",
  "order_not_open",
  "reason_required",
  "void_below_paid",
  "invalid_split",
  "open_bill_changed",
  "order_partially_paid",
  "order_id_taken",
  "line_id_taken",
  "payment_id_taken",
  "payment_wrong_order",
  "unsupported_payment",
  "qris_intent_invalid",
  "qris_intent_used",
  "approval_required",
  "approver_invalid",
  "approval_mismatch",
  "approval_reused",
] as const;

/** needs_review codes of the open-bill mutations and of `order.complete` on an open bill. */
export const OPEN_BILL_REVIEW_CODES = [
  "added_after_paid",
  "added_after_close",
  "order_closed",
  "line_voided",
  "double_payment",
  "paid_after_close",
  "open_bill_changed",
  "payment_over",
] as const;
