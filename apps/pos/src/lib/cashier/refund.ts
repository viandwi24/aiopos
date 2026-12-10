// Refund of a paid order from the local history (CORE-24), pure. The amounts come only from `refundOrder` and
// `splitRefund` in @pos/contracts (the server recomputes with the same vectors and flags a difference); this file
// only gathers their input from the stored rows and shapes the `refund.create` payload and the local row.

import {
  computeOrder,
  type Discount,
  type RefundInput,
  type RefundResult,
  refundOrder,
  serviceApplies,
  splitRefund,
} from "@pos/contracts";
import type { RefundCreatePayload, Row } from "@pos/sync";
import { modifiersTotal } from "./modifiers";
import { milliText } from "./openbill";
import { appliedFees, chargeRows, moneyCharges, readCharges } from "./pricing";
import { readDiscount, readModifiers } from "./rows";
import type { CartDiscount, OrderType, Pricing, SalePayment } from "./types";

export const REFUNDS_TABLE = "refunds";
export const MAX_REFUND_NOTE = 200;

export type RefundReason = "returned" | "wrong_order" | "overpaid" | "other";

/** One line of a paid order as the refund screen offers it. */
export interface RefundableLine {
  id: string;
  name: string;
  qty_milli: number;
  /** Price per unit as sold (for the slip only; amounts come from `refundOrder`). */
  unit_price: number;
  /** Refunded before, in thousandths. */
  refunded_milli: number;
  /** order_lines.net as computed when the order was paid. */
  net: number;
  refunded_amount: number;
  tax_exempt: boolean;
  fee_flag?: boolean;
}

/** What a refund is computed from: the order's lines and totals, its payments, and what was refunded before. */
export interface RefundBasis {
  order_id: string;
  lines: RefundableLine[];
  service_charge_total: number;
  tax_total: number;
  rounding: number;
  tax_inclusive: boolean;
  refunded_service: number;
  refunded_tax: number;
  refunded_total: number;
  /** PAR-16: the order's amount per tax and per fee, and what earlier refunds gave back of each (empty without them). */
  tax_amounts: number[];
  fee_amounts: number[];
  refunded_tax_amounts: number[];
  refunded_fee_amounts: number[];
  /** Per fee: it applies to flagged lines only, so a refund gives it back in proportion to those lines. */
  fee_flag_only: boolean[];
  paid_total: number;
  payments: SalePayment[];
}

const num = (v: unknown): number => (typeof v === "number" && Number.isSafeInteger(v) ? v : 0);
const str = (v: unknown): string => (typeof v === "string" ? v : "");
const ORDER_TYPES: ReadonlyArray<string> = ["dine_in", "takeaway", "delivery"];

const toDiscount = (d: CartDiscount | null): Discount | undefined =>
  d ? { kind: d.kind, value: d.value } : undefined;

/**
 * Each active line's net (after both discounts), recomputed with the same function and rates as at payment, and the
 * amount of each tax and fee (PAR-16; absent for one tax and no fee).
 */
export function orderCalc(
  order: Row,
  lines: ReadonlyArray<Row>,
): { nets: number[]; tax_lines?: number[]; fee_lines?: number[]; fee_flag_only?: boolean[] } {
  const ext = (typeof order.ext === "object" && order.ext !== null ? order.ext : {}) as Record<
    string,
    unknown
  >;
  const types = Array.isArray(ext.service_order_types)
    ? (ext.service_order_types.filter((t) => ORDER_TYPES.includes(str(t))) as OrderType[])
    : [];
  const type = ORDER_TYPES.includes(str(order.order_type)) ? (order.order_type as OrderType) : null;
  const pricing: Pricing = { ...readPricingShell(order), ...readCharges(ext) };
  const result = computeOrder({
    lines: lines.map((l) => ({
      unit_price: num(l.unit_price),
      modifiers_total: modifiersTotal(readModifiers(l.modifiers)),
      qty_milli: num(l.qty_milli),
      tax_exempt: l.tax_exempt === true,
      fee_flag: l.fee_flag === true,
      discount: toDiscount(readDiscount(l.discount)),
    })),
    order_discount: toDiscount(readDiscount(ext.discount)),
    service_charge_bp: num(order.service_charge_bp),
    service_applies: serviceApplies(type, types),
    tax_includes_service: order.tax_includes_service === true,
    tax_rate_bp: num(order.tax_rate_bp),
    tax_inclusive: order.tax_inclusive === true,
    ...moneyCharges(pricing, type),
    rounding_mode:
      (["none", "down", "up", "nearest"] as const).find((m) => m === order.rounding_mode) ?? "none",
    rounding_unit: Math.max(num(order.rounding_unit), 1),
  });
  return {
    nets: result.lines.map((l) => l.net),
    ...(result.tax_lines ? { tax_lines: result.tax_lines } : {}),
    ...(result.fee_lines
      ? {
          fee_lines: result.fee_lines,
          fee_flag_only: appliedFees(pricing, type).map((f) => f.applies_to === "product_flag"),
        }
      : {}),
  };
}

/** The fields of `Pricing` a stored order row carries; only the charge lists matter to `moneyCharges`. */
function readPricingShell(order: Row): Pricing {
  return {
    tax_rate_bp: num(order.tax_rate_bp),
    tax_inclusive: order.tax_inclusive === true,
    tax_includes_service: order.tax_includes_service === true,
    service_charge_bp: num(order.service_charge_bp),
    service_order_types: [],
    rounding_mode: "none",
    rounding_unit: 1,
  };
}

/** The named tax and fee rows of a stored paid order, for a reprint (PAR-16); nothing for one tax and no fee. */
export function orderCharges(
  order: Row,
  lines: ReadonlyArray<Row>,
  hidePercent: boolean,
): { taxes?: { label: string; amount: number }[]; fees?: { label: string; amount: number }[] } {
  const ext = (typeof order.ext === "object" && order.ext !== null ? order.ext : {}) as Record<
    string,
    unknown
  >;
  const type = ORDER_TYPES.includes(str(order.order_type)) ? (order.order_type as OrderType) : null;
  const { nets: _nets, ...amounts } = orderCalc(
    order,
    lines.filter((l) => l.status !== "removed"),
  );
  return chargeRows({ ...readPricingShell(order), ...readCharges(ext) }, type, amounts, hidePercent);
}

/** Each active line's net: `orderCalc` without the tax and fee amounts. */
export function lineNets(order: Row, lines: ReadonlyArray<Row>): number[] {
  return orderCalc(order, lines).nets;
}

/** The refund basis of a stored paid order and the refunds this device already made for it. */
export function refundBasis(
  order: Row,
  lineRows: ReadonlyArray<Row>,
  payments: ReadonlyArray<SalePayment>,
  priorRefunds: ReadonlyArray<Row>,
): RefundBasis {
  const active = lineRows.filter((l) => l.status !== "removed");
  const calc = orderCalc(order, active);
  const nets = calc.nets;
  const taxAmounts = calc.tax_lines ?? [];
  const feeAmounts = calc.fee_lines ?? [];
  const taxBack = taxAmounts.map(() => 0);
  const feeBack = feeAmounts.map(() => 0);
  const before = new Map<string, { milli: number; amount: number }>();
  let service = 0;
  let tax = 0;
  let total = 0;
  for (const r of priorRefunds) {
    service += num(r.service_charge);
    tax += num(r.tax);
    total += num(r.total);
    (Array.isArray(r.tax_parts) ? r.tax_parts : []).forEach((p, i) => {
      if (i < taxBack.length) taxBack[i] += num(p);
    });
    (Array.isArray(r.fee_parts) ? r.fee_parts : []).forEach((p, i) => {
      if (i < feeBack.length) feeBack[i] += num(p);
    });
    for (const l of Array.isArray(r.lines) ? (r.lines as Row[]) : []) {
      const id = str(l.order_line_id);
      const b = before.get(id) ?? { milli: 0, amount: 0 };
      before.set(id, { milli: b.milli + num(l.qty_milli), amount: b.amount + num(l.amount) });
    }
  }
  return {
    order_id: order.id,
    lines: active.map((l, i) => ({
      id: l.id,
      name: l.variant_name ? `${str(l.product_name)} ${str(l.variant_name)}` : str(l.product_name),
      qty_milli: num(l.qty_milli),
      unit_price: num(l.unit_price),
      refunded_milli: before.get(l.id)?.milli ?? 0,
      net: nets[i] ?? 0,
      refunded_amount: before.get(l.id)?.amount ?? 0,
      tax_exempt: l.tax_exempt === true,
      fee_flag: l.fee_flag === true,
    })),
    service_charge_total: num(order.service_charge_total),
    tax_total: num(order.tax_total),
    rounding: num(order.rounding),
    tax_inclusive: order.tax_inclusive === true,
    refunded_service: service,
    refunded_tax: tax,
    refunded_total: total,
    tax_amounts: taxAmounts,
    fee_amounts: feeAmounts,
    refunded_tax_amounts: taxBack,
    refunded_fee_amounts: feeBack,
    fee_flag_only: calc.fee_flag_only ?? [],
    paid_total: num(order.paid_total) || num(order.total),
    payments: [...payments],
  };
}

/** Quantity still refundable on a line, in thousandths. */
export const refundable = (l: RefundableLine): number => Math.max(l.qty_milli - l.refunded_milli, 0);

/** Why a selection cannot be refunded; null when it can. */
export function checkSelection(
  basis: RefundBasis,
  qty: Readonly<Record<string, number>>,
): "nothing" | "too_much" | "fraction" | null {
  let any = false;
  for (const l of basis.lines) {
    const now = qty[l.id] ?? 0;
    if (now === 0) continue;
    if (now < 0 || now > refundable(l)) return "too_much";
    if (!Number.isSafeInteger(now)) return "fraction";
    any = true;
  }
  return any ? null : "nothing";
}

/** The refund of `qty` (thousandths per line id) through `refundOrder`. */
export function computeRefund(basis: RefundBasis, qty: Readonly<Record<string, number>>): RefundResult {
  const input: RefundInput = {
    lines: basis.lines.map((l) => ({
      net: l.net,
      qty_milli: l.qty_milli,
      tax_exempt: l.tax_exempt,
      fee_flag: l.fee_flag === true,
      refunded_qty_milli: l.refunded_milli,
      refunded_amount: l.refunded_amount,
      qty_milli_now: qty[l.id] ?? 0,
    })),
    service_charge_total: basis.service_charge_total,
    tax_total: basis.tax_total,
    rounding: basis.rounding,
    tax_inclusive: basis.tax_inclusive,
    refunded_service_charge: basis.refunded_service,
    refunded_tax: basis.refunded_tax,
    ...(basis.tax_amounts.length > 0
      ? { tax_amounts: basis.tax_amounts, refunded_tax_amounts: basis.refunded_tax_amounts }
      : {}),
    ...(basis.fee_amounts.length > 0
      ? {
          fee_amounts: basis.fee_amounts,
          refunded_fee_amounts: basis.refunded_fee_amounts,
          fee_flag_only: basis.fee_flag_only,
        }
      : {}),
  };
  return refundOrder(input);
}

/** One way the money goes back. */
export interface RefundOut {
  method_code: string;
  method_name: string;
  kind: "cash" | "manual";
  amount: number;
}

/**
 * The default (CORE-24 rule 3): back to the order's own payments in proportion to what each paid
 * (`splitRefund`), with payments of the same method put together. A method that took nothing is left out.
 */
export function defaultRefundOut(total: number, payments: ReadonlyArray<SalePayment>): RefundOut[] {
  if (payments.length === 0) return [];
  const shares = splitRefund(
    total,
    payments.map((p) => p.amount),
  );
  const out: RefundOut[] = [];
  payments.forEach((p, i) => {
    if (shares[i] <= 0) return;
    // Kasbon is refused as a refund method (sales.md refund rule 5): its share goes back in cash.
    const to =
      p.kind === "receivable"
        ? { method_code: "cash", method_name: "Tunai", kind: "cash" as const }
        : {
            method_code: p.method_code,
            method_name: p.method_name,
            // QRIS goes back as a manual refund (sales.md refund rule 5, payments.md CORE-17).
            kind: p.kind === "qris" ? ("manual" as const) : p.kind,
          };
    const same = out.find((o) => o.method_code === to.method_code);
    if (same) same.amount += shares[i];
    else out.push({ ...to, amount: shares[i] });
  });
  return out;
}

export interface RefundDraft {
  id: string;
  basis: RefundBasis;
  qty: Record<string, number>;
  reason: RefundReason;
  note: string;
  restock: boolean;
  out: RefundOut[];
  shift_id: string | null;
  created_at: string;
}

export type RefundProblem =
  | "nothing"
  | "too_much"
  | "fraction"
  | "note_required"
  | "payments_mismatch"
  | "no_shift"
  | "exceeds_paid";

/** Every check the server would refuse for, done on the device first. */
export function checkRefund(d: RefundDraft): RefundProblem | null {
  const sel = checkSelection(d.basis, d.qty);
  if (sel) return sel;
  const note = d.note.trim();
  if (d.reason === "other" && note === "") return "note_required";
  if ([...note].length > MAX_REFUND_NOTE) return "note_required";
  const r = computeRefund(d.basis, d.qty);
  if (r.total <= 0) return "nothing";
  if (r.total > d.basis.paid_total - d.basis.refunded_total) return "exceeds_paid";
  const out = d.out.filter((o) => o.amount > 0);
  if (out.length === 0 || out.length > 10 || out.reduce((s, o) => s + o.amount, 0) !== r.total)
    return "payments_mismatch";
  if (out.some((o) => o.kind === "cash") && !d.shift_id) return "no_shift";
  return null;
}

/** The `refund.create` payload and the local row kept for the next refund's basis and the history. */
export function buildRefund(
  d: RefundDraft,
  newId: () => string,
): { payload: RefundCreatePayload; row: Row; result: RefundResult } {
  const result = computeRefund(d.basis, d.qty);
  const note = d.note.trim();
  const picked = d.basis.lines
    .map((l, i) => ({ l, i, now: d.qty[l.id] ?? 0 }))
    .filter((x) => x.now > 0)
    .map((x) => ({ ...x, id: newId() }));
  const out = d.out.filter((o) => o.amount > 0).map((o) => ({ ...o, id: newId() }));
  const payload: RefundCreatePayload = {
    refund: {
      id: d.id,
      order_id: d.basis.order_id,
      shift_id: d.shift_id,
      reason_code: d.reason,
      reason_note: note === "" ? null : note,
      restock: d.restock,
      total: result.total,
      created_at: d.created_at,
    },
    lines: picked.map((x) => ({
      id: x.id,
      order_line_id: x.l.id,
      qty: Number(milliText(x.now)),
      amount: result.lines[x.i].amount,
    })),
    payments: out.map((o) => ({ id: o.id, method_code: o.method_code, amount: o.amount })),
  };
  const row: Row = {
    id: d.id,
    order_id: d.basis.order_id,
    shift_id: d.shift_id,
    reason_code: d.reason,
    reason_note: note === "" ? null : note,
    restock: d.restock,
    total: result.total,
    lines_amount: result.lines_amount,
    service_charge: result.service_charge,
    tax: result.tax,
    fee_total: result.fee_total ?? 0,
    ...(result.tax_parts ? { tax_parts: result.tax_parts } : {}),
    ...(result.fee_parts ? { fee_parts: result.fee_parts } : {}),
    rounding: result.rounding,
    created_at: d.created_at,
    lines: picked.map((x) => ({
      id: x.id,
      order_line_id: x.l.id,
      name: x.l.name,
      unit_price: x.l.unit_price,
      qty_milli: x.now,
      amount: result.lines[x.i].amount,
      tax: result.lines[x.i].tax,
    })),
    payments: out,
  };
  return { payload, row, result };
}
