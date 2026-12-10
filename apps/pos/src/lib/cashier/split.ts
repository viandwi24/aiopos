// Split bill (CORE-15), pure. Per item: each unit of a line is given to one part (a weighed line moves whole),
// checked with `checkSplit` and previewed with `splitItems` from @pos/contracts, then sent as `order.split`.
// Equal and free amount do not split the order: they are part payments (`order.add_payment`) of one bill, with
// the parts from `splitEqual`. No rupiah is added up here.

import {
  checkSplit,
  type OrderInput,
  type SplitCheck,
  type SplitChild,
  type SplitPart,
  serviceApplies,
  splitEqual,
  splitItems,
} from "@pos/contracts";
import type { OrderSplitPayload } from "@pos/sync";
import { activeLines, amountDue } from "./cart";
import { modifiersTotal } from "./modifiers";
import { milliText } from "./openbill";
import { moneyCharges } from "./pricing";
import type { Cart, CartLine } from "./types";

export const MIN_PARTS = 2;
export const MAX_PARTS = 20;

/** Which part each unit of a line goes to: one entry per whole unit, or one entry for a weighed line. */
export type Assignment = Record<string, number[]>;

/** Units a line can be cut into: whole units, or 1 (the whole line) for a weighed quantity. */
export function unitsOf(l: CartLine): number {
  return l.qty_milli % 1000 === 0 ? l.qty_milli / 1000 : 1;
}

/** What the split dialog starts from when it opens: a bill with money on it starts on "equal". */
export function openSplit(cart: Cart): {
  mode: "items" | "equal";
  n: number;
  a: Assignment;
  equalBase: number;
  paidParts: number;
} {
  return {
    mode: (cart.open?.paid_total ?? 0) > 0 ? "equal" : "items",
    n: 2,
    a: startAssignment(cart),
    equalBase: amountDue(cart),
    paidParts: 0,
  };
}

/** Everything in part 0: the start of the per-item screen. */
export function startAssignment(cart: Cart): Assignment {
  return Object.fromEntries(
    activeLines(cart).map((l) => [l.id, Array.from({ length: unitsOf(l) }, () => 0)]),
  );
}

/** Give one unit of a line to another part. */
export function assign(a: Assignment, lineId: string, unit: number, part: number): Assignment {
  const units = a[lineId];
  if (!units || unit < 0 || unit >= units.length) return a;
  return { ...a, [lineId]: units.map((p, i) => (i === unit ? part : p)) };
}

/** Parts that got nothing are dropped by the caller; this keeps `n` parts so the screen does not jump. */
export function toParts(cart: Cart, a: Assignment, n: number): SplitPart[] {
  const lines = activeLines(cart);
  return Array.from({ length: n }, (_, part) => ({
    lines: lines.flatMap((l, index) => {
      const units = a[l.id] ?? [];
      const count = units.filter((p) => p === part).length;
      if (count === 0) return [];
      const whole = units.length === 1 && l.qty_milli % 1000 !== 0;
      return [{ line: index, qty_milli: whole ? l.qty_milli : count * 1000 }];
    }),
  }));
}

/** The parent as `checkSplit` and `splitItems` want it: active lines, the bill's rates, no discounts. */
export function parentInput(cart: Cart): OrderInput {
  const p = cart.pricing;
  return {
    lines: activeLines(cart).map((l) => ({
      unit_price: l.unit_price,
      modifiers_total: modifiersTotal(l.modifiers),
      qty_milli: l.qty_milli,
      tax_exempt: l.tax_exempt,
      fee_flag: l.fee_flag === true,
    })),
    service_charge_bp: p.service_charge_bp,
    service_applies: serviceApplies(cart.order_type, p.service_order_types),
    tax_includes_service: p.tax_includes_service,
    tax_rate_bp: p.tax_rate_bp,
    tax_inclusive: p.tax_inclusive,
    ...moneyCharges(p, cart.order_type),
    rounding_mode: p.rounding_mode,
    rounding_unit: p.rounding_unit,
  };
}

export type SplitProblem = SplitCheck | "paid" | "discounts" | "unsaved" | "fixed_fee";

/** The preview: the check (empty when valid) and, when valid, each child's totals from `splitItems`. */
export function previewSplit(
  cart: Cart,
  a: Assignment,
  n: number,
): { problem: SplitProblem | ""; children: SplitChild[] } {
  if ((cart.open?.paid_total ?? 0) > 0) return { problem: "paid", children: [] };
  if (cart.discount || activeLines(cart).some((l) => l.discount))
    return { problem: "discounts", children: [] };
  const parts = toParts(cart, a, n);
  const input = parentInput(cart);
  // A fixed fee is charged once per order, so each child would charge it again; the server refuses (invalid_split).
  if ((input.fees ?? []).some((f) => f.kind === "amount" && f.value > 0))
    return { problem: "fixed_fee", children: [] };
  const problem = checkSplit(input, parts);
  if (problem) return { problem, children: [] };
  return { problem: "", children: splitItems(input, parts) };
}

/** The `order.split` payload; `ids` and `numbers` are made by the caller (UUIDv7 and this device's receipt numbers). */
export function splitPayload(
  cart: Cart,
  a: Assignment,
  n: number,
  childIds: ReadonlyArray<string>,
  numbers: ReadonlyArray<string>,
  newId: () => string,
  at: string,
): OrderSplitPayload {
  const lines = activeLines(cart);
  const parts = toParts(cart, a, n);
  return {
    order_id: cart.id,
    children: parts.map((p, i) => ({
      id: childIds[i],
      number: numbers[i],
      created_at: at,
      lines: p.lines.map((sl) => ({
        id: newId(),
        source_line_id: lines[sl.line].id,
        qty: milliText(sl.qty_milli),
      })),
    })),
  };
}

/** "Bagi rata": what is still due in `n` parts (CORE-15 rule 4: the remainder goes to the last part). */
export function equalParts(due: number, n: number): number[] {
  if (!Number.isSafeInteger(n) || n < MIN_PARTS || n > MAX_PARTS) return [];
  return splitEqual(due, n);
}
