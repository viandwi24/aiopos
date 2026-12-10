// Turns a cart and a cash amount into what is written when the order is paid: the local rows and the one
// `order.complete` mutation (docs/architecture/offline-sync.md section 3). Pure: ids and time come from `deps`.
//
// A business that switched the shift rule off (CORE-25 rule 6) pays with `shift: null`; the payment then has no shift.
//
// Payload shape: docs/specs/sales.md and apps/api/internal/core/sales/payload.go (the server recomputes every
// total and flags a difference as `total_mismatch`, so the numbers here are a claim, not the truth):
//   { order, lines, discounts, payments }  each item in the column names of schema.sql.
// Only active lines are sent; a line the cashier removed from the cart never reached the server.
// `order.service_order_types` is the setting the cart was priced with, so the server recomputes the service
// charge with the same rule and not with today's settings.

import { settlePayments } from "@pos/contracts";
import type { Approval, Row } from "@pos/sync";
import { activeLines, type Deps, totals } from "./cart";
import { modifiersTotal } from "./modifiers";
import { checkCash } from "./payment";
import { chargeFields } from "./pricing";
import { cartToRows } from "./rows";
import type { Cart, CartDiscount, CashierSession, Sale, SalePayment, Shift } from "./types";

export const PAID = "paid";
export const CASH = "cash";
/** apps/api sales payload: a reference is at most 100 characters. */
export const MAX_REFERENCE = 100;
/** apps/api sales payload: at most 10 payments on one order. */
export const MAX_TENDERS = 10;

/** One payment as the cashier entered it (CORE-19): cash handed over, or another method's amount. */
export interface TenderInput {
  /** Method code of the business (`payment_method.code`). */
  method_code: string;
  method_name: string;
  /** `receivable`: kasbon (CORE-20), needs the cart's customer and `due_date`. */
  kind: "cash" | "manual" | "receivable" | "qris";
  /** Cash: what was handed over. Other methods: the amount. QRIS: the `captured_amount` of the paid bill. */
  tendered: number;
  reference?: string | null;
  /** Kasbon: YYYY-MM-DD. */
  due_date?: string;
  /** Fixed payment id: the kasbon id is the id of its payment, and an approval names it before it is written. */
  payment_id?: string;
  /** QRIS: the paid bill (`payment_intent`) this payment uses; the server accepts it once (`qris_intent_used`). */
  intent_id?: string;
}

export interface Completion {
  /** Local rows: the order as paid, its payments. */
  puts: Array<{ table: string; row: Row }>;
  /** Payload of the `order.complete` mutation. */
  payload: { order: Row; lines: Row[]; discounts: Row[]; payments: Row[] };
  /** Supervisor approvals for discounts above the giver's limit (mutation envelope, not payload). */
  approvals: Approval[];
  sale: Sale;
}

export type CompletionError = "empty" | "not_enough" | "over" | "invalid_tender";

function discountRow(d: CartDiscount, orderLineId: string | null, amount: number): Row {
  const reason = d.reason.trim();
  return {
    id: d.id,
    order_line_id: orderLineId,
    kind: d.kind,
    value: d.value,
    amount,
    reason: reason === "" ? null : reason,
    created_by: d.created_by,
    created_at: d.created_at,
  };
}

/**
 * The paid order from a cart and the payments entered. `settlePayments` (twin of money.Settle) decides each
 * payment's amount: cash covers at most what is still due and the rest is change; another method is taken as
 * entered and may not pay more than is due. A cash tender that ends up with amount 0 (handed over after the
 * order was already covered) is left out: the server refuses a payment of 0, and that cash all goes back.
 */
export function completeOrder(
  cart: Cart,
  shift: Shift | null,
  session: CashierSession,
  tenders: ReadonlyArray<TenderInput>,
  deps: Deps,
  /** Part payments an open bill already took (`order.add_payment`): counted by the server, not sent again. */
  prior: ReadonlyArray<SalePayment> = [],
): Completion | { error: CompletionError } {
  const lines = activeLines(cart);
  if (lines.length === 0) return { error: "empty" };
  if (tenders.length === 0 || tenders.length > MAX_TENDERS) return { error: "invalid_tender" };
  for (const t of tenders) {
    if (!Number.isSafeInteger(t.tendered) || t.tendered < 0 || t.method_code === "")
      return { error: "invalid_tender" };
    if ([...(t.reference ?? "").trim()].length > MAX_REFERENCE) return { error: "invalid_tender" };
    if (t.kind === "receivable" && (!cart.customer || !t.due_date)) return { error: "invalid_tender" };
    if (t.kind === "qris" && !t.intent_id) return { error: "invalid_tender" };
  }
  // At most one kasbon per sale (receivable_multiple).
  if (tenders.filter((x) => x.kind === "receivable").length > 1) return { error: "invalid_tender" };
  const t = totals(cart);
  const alreadyPaid = prior.reduce((sum, p) => sum + p.amount, 0);
  const settled = settlePayments(
    Math.max(t.total - alreadyPaid, 0),
    tenders.map((x) => ({ kind: x.kind === "cash" ? "cash" : "other", tendered: x.tendered })),
  );
  if (settled.excess > 0) return { error: "over" };
  if (settled.remaining > 0) return { error: "not_enough" };

  const paidAt = deps.now().toISOString();
  const { order, lines: lineRows } = cartToRows(cart);
  const payments: Row[] = [];
  const salePayments: SalePayment[] = [];
  tenders.forEach((tender, i) => {
    const r = settled.payments[i];
    if (r.amount <= 0) return;
    const id = tender.payment_id ?? deps.id();
    const reference = (tender.reference ?? "").trim();
    const cash = tender.kind === "cash";
    const kasbon = tender.kind === "receivable" ? { due_date: tender.due_date as string } : {};
    const qris = tender.kind === "qris" ? { intent_id: tender.intent_id as string } : {};
    const row: Row = {
      id,
      business_id: cart.identity.business_id,
      outlet_id: cart.identity.outlet_id,
      device_id: cart.identity.device_id,
      shift_id: shift?.id ?? null,
      order_id: cart.id,
      method_code: tender.method_code,
      status: "captured",
      amount: r.amount,
      ...(cash ? { tendered: tender.tendered, change_due: r.change_due } : {}),
      ...(tender.kind === "manual" && reference !== "" ? { reference } : {}),
      ...kasbon,
      ...qris,
      created_by: session.membership_id,
      created_at: paidAt,
    };
    payments.push(row);
    salePayments.push({
      id,
      method_code: tender.method_code,
      method_name: tender.method_name,
      kind: tender.kind,
      amount: r.amount,
      ...(cash ? { tendered: tender.tendered, change_due: r.change_due } : {}),
      ...(tender.kind === "manual" && reference !== "" ? { reference } : {}),
      ...kasbon,
      ...qris,
    });
  });
  if (payments.length === 0) return { error: "not_enough" };

  const paidOrder: Row = {
    ...order,
    status: PAID,
    shift_id: shift?.id ?? null,
    paid_total: alreadyPaid + settled.paid,
    closed_by: session.membership_id,
    closed_at: paidAt,
    payment_ids: payments.map((p) => p.id),
    // Kept for the history screen and reprints (CORE-34): who paid how, on this device.
    payments: [...prior, ...salePayments],
    ...(cart.open ? { label: cart.open.label, ext: { ...(order.ext as object), open_bill: true } } : {}),
  };

  const activeIds = new Set(lines.map((l) => l.id));
  const sent = lineRows
    .filter((r) => activeIds.has(r.id))
    .map((r, i) => {
      const { qty_milli: _milli, status: _status, discount: _d, modifiers, ...rest } = r;
      const calc = t.lines[i];
      return {
        ...rest,
        modifiers: Array.isArray(modifiers) ? modifiers : [],
        modifiers_total: modifiersTotal(lines[i].modifiers),
        status: "active",
        gross: calc.gross,
        line_discount: calc.line_discount,
        order_discount_alloc: calc.order_discount_alloc,
        net: calc.net,
      };
    });

  // CORE-12: sent even when empty, so the server checks them instead of trusting the line claims.
  const discounts: Row[] = [];
  const approvals: Approval[] = [];
  lines.forEach((l, i) => {
    if (!l.discount) return;
    discounts.push(discountRow(l.discount, l.id, t.lines[i].line_discount));
    if (l.discount.approval) approvals.push(l.discount.approval);
  });
  if (cart.discount) {
    discounts.push(discountRow(cart.discount, null, t.order_discount));
    if (cart.discount.approval) approvals.push(cart.discount.approval);
  }

  // Local-only columns of the order stay out of the payload.
  const { line_ids: _l, ext: _e, payment_ids: _p, payments: _sp, ...orderBase } = paidOrder;
  const orderOut: Row = {
    ...orderBase,
    service_order_types: [...cart.pricing.service_order_types],
    // PAR-16: the taxes and fees the sale was priced with; absent for one tax and no fee.
    ...chargeFields(cart.pricing),
  };

  const cashTendered = salePayments.reduce((s, p) => s + (p.tendered ?? p.amount), 0);
  return {
    puts: [{ table: "orders", row: paidOrder }, ...payments.map((row) => ({ table: "payments", row }))],
    payload: { order: orderOut, lines: sent, discounts, payments },
    approvals,
    sale: {
      order_id: cart.id,
      number: cart.number,
      total: t.total,
      tendered: cashTendered,
      change: settled.change_total,
      paid_at: paidAt,
      payments: [...prior, ...salePayments],
      ...(cart.customer ? { customer: cart.customer } : {}),
    },
  };
}

/** The whole order in cash (three taps: product, Bayar, Uang pas). Less than the total is refused here. */
export function completeCash(
  cart: Cart,
  shift: Shift | null,
  session: CashierSession,
  tendered: number,
  deps: Deps,
): Completion | { error: CompletionError } {
  if (activeLines(cart).length === 0) return { error: "empty" };
  const check = checkCash(totals(cart).total, tendered);
  if (!check.ok) return { error: "not_enough" };
  return completeOrder(
    cart,
    shift,
    session,
    [{ method_code: CASH, method_name: "Tunai", kind: "cash", tendered }],
    deps,
  );
}

/** The shift row and its mutation payload for opening the drawer with `openingCash`. */
export function openShiftRow(
  identity: Cart["identity"],
  session: CashierSession,
  openingCash: number,
  deps: Deps,
): Shift {
  return {
    id: deps.id(),
    business_id: identity.business_id,
    outlet_id: identity.outlet_id,
    device_id: identity.device_id,
    status: "open",
    opened_by: session.membership_id,
    opened_at: deps.now().toISOString(),
    opening_cash: openingCash,
  };
}
