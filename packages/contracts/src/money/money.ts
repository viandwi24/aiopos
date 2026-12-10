// Order money calculation. Mirrors apps/api/internal/core/sales/money/money.go.
// Rules: docs/architecture/data-model.md section 4. Contract: packages/contracts/test-vectors/money.
// Integer rupiah only. Intermediate products use bigint so a*b never loses precision.

export type Discount = { kind: "percent"; value: number } | { kind: "amount"; value: number };

export type RoundingMode = "none" | "down" | "up" | "nearest";

export interface LineInput {
  unit_price: number;
  modifiers_total?: number;
  qty_milli: number;
  discount?: Discount;
  tax_exempt?: boolean;
  /**
   * The line's product carries the fee flag (PAR-16, "kena biaya kemasan"): fees with `flag_only` apply to flagged
   * lines only.
   */
  fee_flag?: boolean;
}

/**
 * One named tax (PAR-16). `compound`: computed on the taxable base plus every tax listed before it.
 * Ignored when prices include tax.
 */
export interface TaxInput {
  rate_bp: number;
  compound?: boolean;
}

/**
 * One extra fee (PAR-16), already chosen for the order's type by the caller (`feeApplies`). `percent`:
 * `value` is basis points of the order base (subtotal less order discount); `amount`: whole rupiah
 * per order. `taxable`: the fee joins the base the taxes are computed on.
 */
export interface FeeInput {
  kind: "percent" | "amount";
  value: number;
  taxable?: boolean;
  /**
   * Added to the total after rounding and never part of the taxable base (the shipping fee of an online shop order).
   * Overrides `taxable`.
   */
  after_rounding?: boolean;
  /**
   * `applies_to` "product_flag" (PAR-16): the fee applies to lines with `fee_flag` only. `percent` is taken on the
   * net value of those lines (after both discounts); `amount` is charged once when the order has at least one such
   * line. With no flagged line the fee is 0.
   */
  flag_only?: boolean;
}

export interface OrderInput {
  lines: LineInput[];
  order_discount?: Discount;
  service_charge_bp?: number;
  service_applies?: boolean;
  tax_includes_service?: boolean;
  tax_rate_bp?: number;
  tax_inclusive?: boolean;
  /** When not empty, replaces `tax_rate_bp`: several named taxes on one base (PAR-16). */
  taxes?: TaxInput[];
  /** Extra named fees, after the service charge and before the taxes (PAR-16). */
  fees?: FeeInput[];
  rounding_mode?: RoundingMode;
  rounding_unit?: number;
  /**
   * Added to the rounded total (CORE-15): the share of a per-item split's difference a child
   * carries (`splitItems`). Never takes the total below zero. Absent for other orders.
   */
  rounding_adjust?: number;
}

export interface LineResult {
  gross: number;
  line_discount: number;
  order_discount_alloc: number;
  net: number;
}

export interface OrderResult {
  lines: LineResult[];
  subtotal: number;
  discount_total: number;
  order_discount: number;
  service_charge_total: number;
  tax_total: number;
  /** Set only when the input has fees or taxes (PAR-16): per fee and per tax, in input order. */
  fee_total?: number;
  fee_lines?: number[];
  tax_lines?: number[];
  /** The base each tax was computed on, in input order (see `TaxBases` in money.go). */
  tax_bases?: number[];
  rounding: number;
  total: number;
}

/** Round half up of a*b/c for non-negative integers. */
export function rhu(a: bigint, b: bigint, c: bigint): bigint {
  return (a * b + c / 2n) / c;
}

/** Split total across weights; leftover units go to the largest remainders, ties to the earlier line. */
export function allocate(total: bigint, weights: bigint[]): bigint[] {
  const sum = weights.reduce((s, w) => s + w, 0n);
  if (sum === 0n || total === 0n) return weights.map(() => 0n);
  const raw = weights.map((w) => total * w);
  const base = raw.map((r) => r / sum);
  let left = total - base.reduce((s, b) => s + b, 0n);
  const order = weights
    .map((_, i) => i)
    .sort((i, j) => {
      const ri = raw[i] % sum;
      const rj = raw[j] % sum;
      if (ri !== rj) return ri > rj ? -1 : 1;
      return i - j;
    });
  for (const i of order) {
    if (left === 0n) break;
    base[i] += 1n;
    left -= 1n;
  }
  return base;
}

function applyDiscount(amount: bigint, d: Discount | undefined): bigint {
  if (!d) return 0n;
  if (d.kind === "percent") return rhu(amount, BigInt(d.value), 10000n);
  const v = BigInt(d.value);
  return v < amount ? v : amount;
}

function roundTotal(x: bigint, mode: RoundingMode, unit: bigint): bigint {
  if (mode === "none" || unit <= 1n) return x;
  if (mode === "down") return (x / unit) * unit;
  if (mode === "up") return ((x + unit - 1n) / unit) * unit;
  return ((x + unit / 2n) / unit) * unit;
}

function toNumber(v: bigint): number {
  const n = Number(v);
  if (!Number.isSafeInteger(n)) throw new RangeError(`money value out of safe range: ${v}`);
  return n;
}

export function computeOrder(input: OrderInput): OrderResult {
  const lines = input.lines.map((ln) => {
    const gross = rhu(BigInt(ln.unit_price + (ln.modifiers_total ?? 0)), BigInt(ln.qty_milli), 1000n);
    const lineDiscount = applyDiscount(gross, ln.discount);
    return {
      gross,
      lineDiscount,
      net: gross - lineDiscount,
      exempt: ln.tax_exempt === true,
      flagged: ln.fee_flag === true,
    };
  });

  const subtotal = lines.reduce((s, l) => s + l.net, 0n);
  const orderDiscount = applyDiscount(subtotal, input.order_discount);
  const alloc = allocate(
    orderDiscount,
    lines.map((l) => l.net),
  );
  const afterOrder = lines.map((l, i) => l.net - alloc[i]);

  const base = subtotal - orderDiscount;
  const service = input.service_applies ? rhu(base, BigInt(input.service_charge_bp ?? 0), 10000n) : 0n;
  const taxable =
    afterOrder.reduce((s, v, i) => (lines[i].exempt ? s : s + v), 0n) +
    (input.tax_includes_service ? service : 0n);
  const fees = input.fees ?? [];
  const flaggedBase = afterOrder.reduce((s, v, i) => (lines[i].flagged ? s + v : s), 0n);
  const flaggedCount = lines.filter((l) => l.flagged).length;
  const feeLines = fees.map((f) => {
    if (lines.length === 0) return 0n;
    if (f.flag_only && flaggedCount === 0) return 0n;
    if (f.kind !== "percent") return BigInt(f.value);
    return rhu(f.flag_only ? flaggedBase : base, BigInt(f.value), 10000n);
  });
  const feeTotal = feeLines.reduce((s, v) => s + v, 0n);
  const taxableAll =
    taxable + feeLines.reduce((s, v, i) => (fees[i].taxable && !fees[i].after_rounding ? s + v : s), 0n);
  const afterFees = feeLines.reduce((s, v, i) => (fees[i].after_rounding ? s + v : s), 0n);

  const taxes: TaxInput[] =
    input.taxes && input.taxes.length > 0 ? input.taxes : [{ rate_bp: input.tax_rate_bp ?? 0 }];
  let taxLines: bigint[];
  let taxBases: bigint[];
  let tax = 0n;
  let beforeRounding: bigint;
  if (input.tax_inclusive) {
    const rates = taxes.reduce((s, t) => s + BigInt(t.rate_bp), 0n);
    tax = taxableAll - rhu(taxableAll, 10000n, 10000n + rates);
    taxLines = allocate(
      tax,
      taxes.map((t) => BigInt(t.rate_bp)),
    );
    taxBases = taxes.map(() => taxableAll - tax);
    beforeRounding = base + service + feeTotal - afterFees;
  } else {
    taxBases = [];
    taxLines = taxes.map((t) => {
      const b = t.compound ? taxableAll + tax : taxableAll;
      taxBases.push(b);
      const amount = rhu(b, BigInt(t.rate_bp), 10000n);
      tax += amount;
      return amount;
    });
    beforeRounding = base + service + feeTotal - afterFees + tax;
  }

  let rounded = roundTotal(beforeRounding, input.rounding_mode ?? "none", BigInt(input.rounding_unit ?? 1));
  const adjust = BigInt(input.rounding_adjust ?? 0);
  rounded += adjust < -rounded ? -rounded : adjust;

  return {
    lines: lines.map((l, i) => ({
      gross: toNumber(l.gross),
      line_discount: toNumber(l.lineDiscount),
      order_discount_alloc: toNumber(alloc[i]),
      net: toNumber(afterOrder[i]),
    })),
    subtotal: toNumber(subtotal),
    discount_total: toNumber(orderDiscount + lines.reduce((s, l) => s + l.lineDiscount, 0n)),
    order_discount: toNumber(orderDiscount),
    service_charge_total: toNumber(service),
    tax_total: toNumber(tax),
    ...(fees.length > 0 ? { fee_total: toNumber(feeTotal), fee_lines: feeLines.map(toNumber) } : {}),
    ...(input.taxes && input.taxes.length > 0
      ? { tax_lines: taxLines.map(toNumber), tax_bases: taxBases.map(toNumber) }
      : {}),
    rounding: toNumber(rounded - beforeRounding),
    total: toNumber(rounded + afterFees),
  };
}

/** Whether an extra fee applies to an order of this type: no order types means every order, typed or not. */
export function feeApplies(
  orderType: OrderType | string | null | undefined,
  feeOrderTypes: ReadonlyArray<string> | null | undefined,
): boolean {
  if (!feeOrderTypes || feeOrderTypes.length === 0) return true;
  return serviceApplies(orderType, feeOrderTypes);
}

export type OrderType = "dine_in" | "takeaway" | "delivery";

/**
 * Whether the service charge applies to an order of this type: only a typed order of a type the
 * business charges (CORE-13 rule 2). No type (order types off, retail) means no service charge.
 */
export function serviceApplies(
  orderType: OrderType | string | null | undefined,
  serviceOrderTypes: ReadonlyArray<string>,
): boolean {
  return !!orderType && serviceOrderTypes.includes(orderType);
}

/**
 * Whether a discount on `base` stays within `limit_bp` (the staff member's discount_limit_bp,
 * CORE-12 rule 3). A percentage compares its own rate; a fixed amount (cut to base, like
 * computeOrder) compares amount/base with the limit exactly. Base is the line gross for a line
 * discount and the subtotal for an order discount. Outside the limit needs supervisor approval.
 */
export function discountWithinLimit(discount: Discount, base: number, limit_bp: number): boolean {
  return discountBp(discount, base) <= limit_bp;
}

/**
 * Size of a discount in basis points, the unit of the limits: a percentage's own value, or a fixed
 * amount (cut to base) as amount/base rounded up. An approver needs a discount_limit_bp of at least
 * this; send it as the approval's requested size. Mirrors money.DiscountBP in Go.
 */
export function discountBp(discount: Discount, base: number): number {
  if (discount.kind === "percent") return discount.value;
  const b = BigInt(Math.max(base, 0));
  const v = BigInt(Math.max(discount.value, 0));
  const amount = v < b ? v : b;
  if (amount === 0n) return 0;
  return toNumber((amount * 10000n + b - 1n) / b);
}

/** One payment as entered: cash (handed over) or any other method (amount entered). */
export interface Tender {
  kind: "cash" | "other";
  tendered: number;
}

export interface PaymentResult {
  amount: number;
  change_due: number;
}

export interface Settlement {
  payments: PaymentResult[];
  /** Sum of the amounts applied to the order. */
  paid: number;
  /** Still to pay, never negative. */
  remaining: number;
  /** Paid over the total; only a non-cash tender can cause it, and the cashier app must not allow it. */
  excess: number;
  /** Change handed back, from cash tenders only. */
  change_total: number;
}

/**
 * Apply tenders to `total` in order (CORE-19). Cash covers at most what is still due and the rest is
 * change; a non-cash tender is taken as entered. Mirrors money.Settle in Go.
 */
export function settlePayments(total: number, tenders: ReadonlyArray<Tender>): Settlement {
  const t = BigInt(total);
  let paid = 0n;
  let change = 0n;
  const payments = tenders.map((tender) => {
    const due = t - paid > 0n ? t - paid : 0n;
    const handed = BigInt(tender.tendered);
    let amount = handed;
    let changeDue = 0n;
    if (tender.kind === "cash") {
      amount = handed < due ? handed : due;
      changeDue = handed - amount;
    }
    paid += amount;
    change += changeDue;
    return { amount: toNumber(amount), change_due: toNumber(changeDue) };
  });
  return {
    payments,
    paid: toNumber(paid),
    remaining: toNumber(t - paid > 0n ? t - paid : 0n),
    excess: toNumber(paid - t > 0n ? paid - t : 0n),
    change_total: toNumber(change),
  };
}
