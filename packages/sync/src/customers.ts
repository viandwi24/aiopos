import type { Schemas } from "@pos/contracts";

// Typed payloads and entities of customers and kasbon (CORE-30, CORE-20). Shapes come from
// docs/architecture/openapi.yaml (generated into @pos/contracts); rules are in
// docs/specs/customers.md and docs/specs/sales.md ("Kasbon di order.complete").

/** Payload of `customer.upsert`: a new customer (name required) or the fields that changed. */
export type CustomerUpsertPayload = Schemas["CustomerUpsertPayload"];
/** Payload of `receivable.payment`: repayments of kasbon, one payment per kasbon repaid. */
export type ReceivablePaymentPayload = Schemas["ReceivablePaymentPayload"];
export type ReceivablePaymentIn = Schemas["ReceivablePaymentIn"];
/**
 * Sync entity `customer`: customers of the business that are not archived, at most 20.000 on a
 * tablet. Above that the server sends every customer with an open kasbon, then the most recently
 * active; the others are not sent (search them online). Customers created offline are unaffected.
 */
export type DeviceCustomer = Schemas["DeviceCustomer"];
/** Sync entity `receivable`: an open kasbon of the business; paid or written off arrives as archive. */
export type DeviceReceivable = Schemas["DeviceReceivable"];

export const CUSTOMER_ENTITY = "customer";
export const RECEIVABLE_ENTITY = "receivable";
export const CUSTOMER_UPSERT = "customer.upsert";
export const RECEIVABLE_PAYMENT = "receivable.payment";
/** Payment method kind of kasbon (`DevicePaymentMethod.kind`); its code is `receivable`. */
export const RECEIVABLE_KIND = "receivable";

/**
 * The permission an approval names for a kasbon above the customer's limit (CORE-07, CORE-20 rule
 * 4). `target_id` is the kasbon id, which is the id of the kasbon payment in `order.complete`.
 */
export const OVER_LIMIT_PERMISSION = "receivable.over_limit";
/** Who may give kasbon at all; without it the sale is kept and flagged `actor_permission`. */
export const RECEIVABLE_CREATE_PERMISSION = "receivable.create";

/** Codes `order.complete` adds for kasbon (rejected: nothing stored). */
export const KASBON_SALE_REJECT_CODES = [
  "customer_required",
  "unknown_customer",
  "due_date_required",
  "receivable_id_taken",
  "receivable_multiple",
  "customer_archived",
  "receivable_over_total",
] as const;
/** needs_review codes `order.complete` adds for customers and kasbon (after the sales codes). */
export const KASBON_SALE_REVIEW_CODES = ["receivable_over_limit", "customer_unknown"] as const;

/** Codes `customer.upsert` may answer with. */
export const CUSTOMER_UPSERT_REJECT_CODES = [
  "invalid_payload",
  "wrong_scope",
  "unknown_actor",
  "customer_id_taken",
] as const;
export const CUSTOMER_UPSERT_REVIEW_CODES = ["phone_taken", "actor_disabled", "actor_permission"] as const;

/** Codes `receivable.payment` may answer with. */
export const RECEIVABLE_PAYMENT_REJECT_CODES = [
  "invalid_payload",
  "unknown_actor",
  "unknown_receivable",
  "unsupported_payment",
  "payment_id_taken",
] as const;
/** needs_review codes of `receivable.payment`, first that applies answers. */
export const RECEIVABLE_PAYMENT_REVIEW_CODES = [
  "repayment_over",
  "receivable_closed",
  "customer_mismatch",
  "actor_disabled",
  "actor_permission",
  "method_disabled",
  "cash_inconsistent",
] as const;
