// Refund amounts (CORE-24, docs/architecture/data-model.md section 4.3). Mirrors
// apps/api/internal/core/sales/money/refund.go; contract: the "refunds" steps of the money vectors
// (V11 on). Every figure is cumulative (what is refunded after this refund minus what was refunded
// before), so the last refund of a line or of the order takes exactly the remainder. The order's
// rounding is spread over the lines in proportion to their net (allocate: largest remainder, ties to
// the earlier line) and each refund gives back the share of what it refunds (ADR 0021).

import { allocate, rhu } from "./money";

/** One active line of a paid order, what was refunded of it before, and the quantity to refund now. */
export interface RefundLine {
  /** order_lines.net: after both discounts. */
  net: number;
  qty_milli: number;
  tax_exempt?: boolean;
  /** The line carried the product fee flag (PAR-16, order_lines.fee_flag). */
  fee_flag?: boolean;
  /** Refunded before. */
  refunded_qty_milli?: number;
  /** Refunded before (sum of refund_lines.amount). */
  refunded_amount?: number;
  /** To refund now (0: not part of this refund). refunded + now must not pass qty_milli. */
  qty_milli_now: number;
}

export interface RefundInput {
  lines: RefundLine[];
  service_charge_total: number;
  tax_total: number;
  /** orders.rounding, may be negative; each refund gives back the share of the lines it refunds. */
  rounding: number;
  tax_inclusive?: boolean;
  refunded_service_charge?: number;
  refunded_tax?: number;
  /**
   * Per-fee and per-tax amounts of the order (PAR-16) and what earlier refunds gave back of each, in
   * the same order. Absent for an order with one tax and no extra fee.
   */
  fee_amounts?: number[];
  refunded_fee_amounts?: number[];
  /**
   * Per fee (same order as `fee_amounts`): it applies to flagged lines only (`applies_to` "product_flag"), so it is
   * given back in proportion to the value refunded of the flagged lines, not of every line.
   */
  fee_flag_only?: boolean[];
  tax_amounts?: number[];
  refunded_tax_amounts?: number[];
}

export interface RefundLineResult {
  amount: number;
  tax: number;
}

export interface RefundResult {
  lines: RefundLineResult[];
  lines_amount: number;
  service_charge: number;
  tax: number;
  /** Back of the extra fees (part of `total`), per fee and per tax; set only when the input has the amounts. */
  fee_total?: number;
  fee_parts?: number[];
  tax_parts?: number[];
  rounding: number;
  /** Money back to the customer: lines + service charge + tax on top + rounding share. */
  total: number;
  /** After this refund every line is refunded entirely (order status `refunded`). */
  full: boolean;
}

function toNumber(v: bigint): number {
  const n = Number(v);
  if (!Number.isSafeInteger(n)) throw new RangeError(`money value out of safe range: ${v}`);
  return n;
}

const pos = (v: bigint): bigint => (v > 0n ? v : 0n);

/** Compute one refund. Check the quantities first; this trusts them. Mirrors money.Refund in Go. */
export function refundOrder(input: RefundInput): RefundResult {
  let full = true;
  let all = 0n;
  let after = 0n;
  let taxBase = 0n;
  let taxAfter = 0n;
  let flagAll = 0n;
  let flagAfter = 0n;
  const amounts = input.lines.map((l) => {
    const net = BigInt(l.net);
    const qty = BigInt(l.qty_milli);
    const now = BigInt(l.qty_milli_now);
    const before = BigInt(l.refunded_amount ?? 0);
    const cum = BigInt(l.refunded_qty_milli ?? 0) + now;
    let target = net;
    if (cum < qty) {
      full = false;
      target = rhu(net, cum, qty);
    }
    const amount = now > 0n ? pos(target - before) : 0n;
    all += net;
    after += before + amount;
    if (l.fee_flag) {
      flagAll += net;
      flagAfter += before + amount;
    }
    if (!l.tax_exempt) {
      taxBase += net;
      taxAfter += before + amount;
    }
    return amount;
  });

  const svcTotal = BigInt(input.service_charge_total);
  const svcBefore = BigInt(input.refunded_service_charge ?? 0);
  let service = 0n;
  if (all > 0n) service = pos(rhu(svcTotal, after, all) - svcBefore);
  else if (full) service = pos(svcTotal - svcBefore);

  const feeParts = (input.fee_amounts ?? []).map((fee, i) => {
    const before = BigInt(input.refunded_fee_amounts?.[i] ?? 0);
    const [a, b] = input.fee_flag_only?.[i] ? [flagAll, flagAfter] : [all, after];
    if (a > 0n) return pos(rhu(BigInt(fee), b, a) - before);
    return full ? pos(BigInt(fee) - before) : 0n;
  });
  const feeTotal = feeParts.reduce((s, v) => s + v, 0n);

  let weights: bigint[];
  if (taxBase === 0n) {
    taxBase = all;
    taxAfter = after;
    weights = amounts.slice();
  } else {
    weights = amounts.map((a, i) => (input.lines[i].tax_exempt ? 0n : a));
  }
  const taxTotal = BigInt(input.tax_total);
  const taxBefore = BigInt(input.refunded_tax ?? 0);
  let tax = 0n;
  if (full) tax = pos(taxTotal - taxBefore);
  else if (taxBase > 0n) tax = pos(rhu(taxTotal, taxAfter, taxBase) - taxBefore);
  const lineTax = allocate(tax, weights);
  const taxParts = (input.tax_amounts ?? []).length
    ? allocate(
        tax,
        (input.tax_amounts ?? []).map((t, i) =>
          pos(BigInt(t) - BigInt(input.refunded_tax_amounts?.[i] ?? 0)),
        ),
      )
    : [];

  const linesAmount = amounts.reduce((s, a) => s + a, 0n);
  // Rounding: each line's share, by quantity refunded so far; the share refunded before follows from
  // refunded_qty_milli alone. With no line value to spread it over, it goes back with the last refund.
  let rounding = 0n;
  const orderRounding = BigInt(input.rounding);
  if (all > 0n) {
    const share = allocateSigned(
      orderRounding,
      input.lines.map((l) => BigInt(l.net)),
    );
    input.lines.forEach((l, i) => {
      const now = BigInt(l.qty_milli_now);
      if (now <= 0n) return;
      const qty = BigInt(l.qty_milli);
      const before = BigInt(l.refunded_qty_milli ?? 0);
      rounding += qtyShare(share[i], before + now, qty) - qtyShare(share[i], before, qty);
    });
  } else if (full) {
    rounding = orderRounding;
  }
  const total = linesAmount + service + feeTotal + rounding + (input.tax_inclusive ? 0n : tax);
  return {
    lines: amounts.map((a, i) => ({ amount: toNumber(a), tax: toNumber(lineTax[i]) })),
    lines_amount: toNumber(linesAmount),
    service_charge: toNumber(service),
    tax: toNumber(tax),
    ...(feeParts.length > 0 ? { fee_total: toNumber(feeTotal), fee_parts: feeParts.map(toNumber) } : {}),
    ...(taxParts.length > 0 ? { tax_parts: taxParts.map(toNumber) } : {}),
    rounding: toNumber(rounding),
    total: toNumber(total),
    full,
  };
}

/** Part of a line's rounding share for qty of its total; half away from zero, whole qty whole share. */
function qtyShare(share: bigint, qty: bigint, total: bigint): bigint {
  if (qty >= total) return share;
  if (qty <= 0n) return 0n;
  return share < 0n ? -rhu(-share, qty, total) : rhu(share, qty, total);
}

/** allocate for a total that may be negative: the magnitude is allocated, the sign put back. */
export function allocateSigned(total: bigint, weights: bigint[]): bigint[] {
  if (total >= 0n) return allocate(total, weights);
  return allocate(-total, weights).map((v) => -v);
}

/**
 * Default split of a refund over the order's payments (CORE-24 rule 3): in proportion to what each
 * paid, ties to the earlier payment. The cashier may send the money back another way. Mirrors
 * money.SplitRefund in Go.
 */
export function splitRefund(total: number, paid: ReadonlyArray<number>): number[] {
  return allocate(
    BigInt(total),
    paid.map((p) => BigInt(p)),
  ).map(toNumber);
}
