// Cart operations: pure functions from one cart to the next, no storage and no screen. Money comes only
// from `computeOrder` in @pos/contracts (hard rule 2); this file never adds prices up itself.

import { baseQtyMilli, computeOrder, type Discount, type OrderResult, serviceApplies } from "@pos/contracts";
import { resolveLinePrice } from "./line-price";
import { modifiersTotal, sameModifiers } from "./modifiers";
import { moneyCharges } from "./pricing";
import type {
  Cart,
  CartDiscount,
  CartLine,
  CatalogProduct,
  CatalogVariant,
  LineModifier,
  LineUnit,
  OrderType,
} from "./types";

/** Quantities are thousandths. Up to 9.999,999 per line keeps every product far inside safe integers. */
export const MAX_QTY_MILLI = 9_999_999;
export const MAX_NOTE_LENGTH = 200;

export interface Deps {
  /** A new UUIDv7 (client-made ids, hard rule 4). */
  id: () => string;
  now: () => Date;
}

export function activeLines(cart: Cart): CartLine[] {
  return cart.lines.filter((l) => l.status === "active");
}

/** Number of distinct lines the cashier sees. */
export function lineCount(cart: Cart | null): number {
  return cart ? activeLines(cart).length : 0;
}

/** Quantity of one product across its variants, in thousandths (for the badge on the product tile). */
export function qtyOfProduct(cart: Cart | null, productId: string): number {
  if (!cart) return 0;
  return activeLines(cart)
    .filter((l) => l.product_id === productId)
    .reduce((sum, l) => sum + l.qty_milli, 0);
}

function mapLine(cart: Cart, lineId: string, fn: (line: CartLine) => CartLine): Cart {
  return { ...cart, lines: cart.lines.map((l) => (l.id === lineId && l.status === "active" ? fn(l) : l)) };
}

/**
 * Tap on a product: one more of the same variant, or a new line of 1. The existing line is found by
 * variant (and the same options) so tapping twice makes "2", not two lines (CORE-11 rule 2). A line with
 * its own discount is left alone: the discount was given for that quantity.
 */
export function addItem(
  cart: Cart,
  product: CatalogProduct,
  variant: CatalogVariant,
  deps: Deps,
  qtyMilli = 1000,
  modifiers: LineModifier[] = [],
  unit?: LineUnit,
  separate = false,
): Cart {
  // `separate` always starts a new line (a loyalty reward must never merge with paid units). A line with a
  // discount, a 100% reward included, is never merged into either: the discount was given for its quantity.
  const existing = separate
    ? undefined
    : activeLines(cart).find(
        (l) =>
          l.variant_id === variant.id &&
          sameModifiers(l.modifiers, modifiers) &&
          !l.discount &&
          (l.unit?.id ?? null) === (unit?.id ?? null),
      );
  if (existing) return setQty(cart, existing.id, existing.qty_milli + qtyMilli);
  if (qtyMilli <= 0 || qtyMilli > MAX_QTY_MILLI) return cart;
  const variantName = product.variants.length > 1 ? variant.name : "";
  let line: CartLine = {
    id: deps.id(),
    product_id: product.id,
    variant_id: variant.id,
    product_name: product.name,
    // An extra unit is named on the line, so the receipt and the history read "Mie Instan, Dus".
    variant_name:
      unit && unit.id !== null ? [variantName, unit.name].filter(Boolean).join(" · ") : variantName,
    category_id: product.category_id,
    qty_milli: qtyMilli,
    unit_price: variant.price,
    tax_exempt: product.tax_exempt,
    ...(product.fee_flag ? { fee_flag: true } : {}),
    note: "",
    status: "active",
    created_at: deps.now().toISOString(),
    ...(modifiers.length > 0 ? { modifiers: modifiers.map((m) => ({ ...m })) } : {}),
  };
  if (unit) {
    line = { ...line, unit: { ...unit }, base_price: variant.price };
    line = { ...line, unit_price: priceAtQty(cart, line) };
  }
  return { ...cart, lines: [...cart.lines, line] };
}

/**
 * Give the active lines a new unit price: `price(line)` for every line `keep` does not protect (lines an open
 * bill already saved keep theirs). Only `unit_price` changes, so `computeOrder` stays the one place that adds
 * money up. The same cart comes back when nothing changed.
 */
export function repriceLines(
  cart: Cart,
  price: (line: CartLine) => number,
  keep: (lineId: string) => boolean,
): Cart {
  let changed = false;
  const lines = cart.lines.map((l) => {
    if (l.status !== "active" || keep(l.id)) return l;
    const next = price(l);
    if (!Number.isSafeInteger(next) || next < 0) return l;
    // A line with a unit keeps the price of its unit apart from the quantity tier: `next` is that price.
    if (l.unit) {
      const rebased = { ...l, base_price: next };
      const unitPrice = priceAtQty(cart, rebased);
      if (unitPrice === l.unit_price && next === l.base_price) return l;
      changed = true;
      return { ...rebased, unit_price: unitPrice };
    }
    if (next === l.unit_price) return l;
    changed = true;
    return { ...l, unit_price: next };
  });
  return changed ? { ...cart, lines } : cart;
}

/** Put (or replace) the discount of one active line; null removes it. */
export function setLineDiscount(cart: Cart, lineId: string, discount: CartDiscount | null): Cart {
  if (!activeLines(cart).some((l) => l.id === lineId)) return cart;
  return mapLine(cart, lineId, (l) => ({ ...l, discount }));
}

/** Put (or replace) the order discount; null removes it. */
export function setOrderDiscount(cart: Cart, discount: CartDiscount | null): Cart {
  return { ...cart, discount };
}

/** Set a line's quantity. Zero or less removes it (free while the order is only a cart, CORE-23 rule 1). */
export function setQty(cart: Cart, lineId: string, qtyMilli: number): Cart {
  if (qtyMilli <= 0) return removeLine(cart, lineId);
  if (qtyMilli > MAX_QTY_MILLI) return cart;
  return mapLine(cart, lineId, (l) => {
    const next = { ...l, qty_milli: qtyMilli };
    // A wholesale tier depends on the quantity (retail.units); a line without a unit keeps its price as always.
    return next.unit ? { ...next, unit_price: priceAtQty(cart, next) } : next;
  });
}

/** The unit price of a line with a unit at its quantity: a module's tier price, else the price before tiers. */
function priceAtQty(cart: Cart, line: CartLine): number {
  return resolveLinePrice(line, { cartId: cart.id }) ?? line.base_price ?? line.unit_price;
}

/** Quantity of a line in base units, in thousandths: what leaves the shelf (retail.units). Equals the quantity without a unit. */
export function lineStockQty(line: CartLine): number {
  return line.unit ? baseQtyMilli(line.qty_milli, line.unit.factor_milli) : line.qty_milli;
}

export function removeLine(cart: Cart, lineId: string): Cart {
  return mapLine(cart, lineId, (l) => ({ ...l, status: "removed" }));
}

/** Empty the cart; the order discount goes with the lines (it was given for what was in it). */
export function clearLines(cart: Cart): Cart {
  return {
    ...cart,
    discount: null,
    lines: cart.lines.map((l) => (l.status === "active" ? { ...l, status: "removed" } : l)),
  };
}

export function setNote(cart: Cart, lineId: string, note: string): Cart {
  return mapLine(cart, lineId, (l) => ({ ...l, note: note.slice(0, MAX_NOTE_LENGTH) }));
}

export function setOrderType(cart: Cart, orderType: OrderType | null): Cart {
  return { ...cart, order_type: orderType };
}

const toDiscount = (d: CartDiscount | null | undefined): Discount | undefined =>
  d
    ? d.kind === "percent"
      ? { kind: "percent", value: d.value }
      : { kind: "amount", value: d.value }
    : undefined;

/** Totals for the order as it stands, from the same function the server's numbers must match. */
export function totals(cart: Cart): OrderResult {
  const p = cart.pricing;
  return computeOrder({
    lines: activeLines(cart).map((l) => ({
      unit_price: l.unit_price,
      modifiers_total: modifiersTotal(l.modifiers),
      qty_milli: l.qty_milli,
      tax_exempt: l.tax_exempt,
      fee_flag: l.fee_flag === true,
      discount: toDiscount(l.discount),
    })),
    order_discount: toDiscount(cart.discount),
    service_charge_bp: p.service_charge_bp,
    // CORE-13 rule 2: only a typed order of a type the business charges (money.ServiceApplies).
    service_applies: serviceApplies(cart.order_type, p.service_order_types),
    tax_includes_service: p.tax_includes_service,
    tax_rate_bp: p.tax_rate_bp,
    tax_inclusive: p.tax_inclusive,
    ...moneyCharges(p, cart.order_type),
    rounding_mode: p.rounding_mode,
    rounding_unit: p.rounding_unit,
    // A child of a per-item split carries its share of the split difference (CORE-15).
    rounding_adjust: cart.open?.rounding_adjust || undefined,
  });
}

/** What is still to pay: the total less what an open bill already took in part payments (CORE-15). */
export function amountDue(cart: Cart): number {
  return Math.max(totals(cart).total - (cart.open?.paid_total ?? 0), 0);
}

/** Total of one line as shown in the cart: (price + options) times quantity, minus its own discount. */
export function lineTotal(line: CartLine): number {
  return computeOrder({
    lines: [
      {
        unit_price: line.unit_price,
        modifiers_total: modifiersTotal(line.modifiers),
        qty_milli: line.qty_milli,
        tax_exempt: line.tax_exempt,
        fee_flag: line.fee_flag === true,
        discount: toDiscount(line.discount),
      },
    ],
  }).subtotal;
}

/** Line before its discount (gross), for showing the struck-through price next to a discounted one. */
export function lineGross(line: CartLine): number {
  return lineTotal({ ...line, discount: null });
}

/** "2", "1,25", "0,5": Indonesian decimal comma, no trailing zeros (docs/ux/ux-principles.md section 8). */
export function formatQty(milli: number): string {
  const whole = Math.trunc(milli / 1000);
  const frac = String(milli % 1000)
    .padStart(3, "0")
    .replace(/0+$/, "");
  return frac === "" ? `${whole}` : `${whole},${frac}`;
}

/**
 * Text typed by the cashier to thousandths. Comma or dot is the decimal mark, at most three decimals.
 * Null when it is not a number above zero within the limit.
 */
export function parseQty(text: string): number | null {
  const m = /^(\d{1,4})(?:[.,](\d{1,3}))?$/.exec(text.trim());
  if (!m) return null;
  const milli = Number(m[1]) * 1000 + Number((m[2] ?? "").padEnd(3, "0"));
  return milli > 0 && milli <= MAX_QTY_MILLI ? milli : null;
}

/** The line an add landed on: the new one, or the existing one that took the quantity; null when nothing changed. */
export function lineIdAfterAdd(before: Cart, after: Cart): string | null {
  const known = new Set(before.lines.map((l) => l.id));
  const fresh = after.lines.find((l) => !known.has(l.id));
  if (fresh) return fresh.id;
  if (after === before) return null;
  return after.lines.find((l, i) => l !== before.lines[i] && l.status === "active")?.id ?? null;
}
