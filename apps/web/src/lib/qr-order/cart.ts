// Pure rules of the guest's order page (docs/specs/modules/fnb-qr-order.md): what a line may hold, the limits the
// server also enforces, and the body that is sent. The prices shown here are for the guest's eyes only; the
// request carries no price at all and the server computes the order from the catalog.
import { computeOrder, type Schemas } from "@pos/contracts";

export type Menu = Schemas["PublicQrMenu"];
export type MenuProduct = Menu["products"][number];
export type MenuGroup = MenuProduct["modifier_groups"][number];

export const MAX_LINES = 30;
export const MAX_QTY_PER_LINE = 20;
export const MAX_QTY_TOTAL = 60;
export const MAX_LINE_NOTE = 100;
export const MAX_ORDER_NOTE = 200;
export const MAX_NAME = 40;

export interface CartLine {
  /** Local key: variant plus the sorted options, so the same choice adds up. */
  key: string;
  product_id: string;
  product_name: string;
  variant_id: string;
  variant_name: string;
  unit_price: number;
  modifier_ids: string[];
  modifier_names: string[];
  modifiers_total: number;
  qty: number;
  note: string;
}

export const lineKey = (variantId: string, modifierIds: readonly string[], note: string): string =>
  `${variantId}|${[...modifierIds].sort().join(",")}|${note.trim()}`;

/** What is wrong with the choice in each group of a product, by group id. Empty: it may be added. */
export type GroupProblem = "below_min" | "above_max";
export function checkChoice(
  groups: readonly MenuGroup[],
  picked: Readonly<Record<string, readonly string[]>>,
): Record<string, GroupProblem> {
  const out: Record<string, GroupProblem> = {};
  for (const g of groups) {
    const n = (picked[g.id] ?? []).length;
    if (n < g.min_select) out[g.id] = "below_min";
    else if (n > g.max_select) out[g.id] = "above_max";
  }
  return out;
}

/** One tap on an option: a group of at most one behaves like a radio, a larger one toggles up to its maximum. */
export function toggleOption(g: MenuGroup, picked: readonly string[], optionId: string): string[] {
  if (picked.includes(optionId))
    return g.min_select >= 1 && g.max_select === 1 ? [...picked] : picked.filter((id) => id !== optionId);
  if (g.max_select === 1) return [optionId];
  return picked.length >= g.max_select ? [...picked] : [...picked, optionId];
}

export function totalQty(lines: readonly CartLine[]): number {
  return lines.reduce((s, l) => s + l.qty, 0);
}

/** Subtotal for display, through the shared money function (no tax, no service: the till adds them). */
export function subtotal(lines: readonly CartLine[]): number {
  return computeOrder({
    lines: lines.map((l) => ({
      unit_price: l.unit_price,
      modifiers_total: l.modifiers_total,
      qty_milli: l.qty * 1000,
      tax_exempt: false,
    })),
    service_charge_bp: 0,
    service_applies: false,
    tax_includes_service: false,
    tax_rate_bp: 0,
    tax_inclusive: false,
    rounding_mode: "none",
    rounding_unit: 0,
  }).subtotal;
}

export type AddResult = "ok" | "too_many_lines" | "too_many_items";

/** Adds a line (or more of the same one) within the limits. */
export function addLine(
  lines: readonly CartLine[],
  line: CartLine,
): { lines: CartLine[]; result: AddResult } {
  const same = lines.find((l) => l.key === line.key);
  const next = same ? lines.map((l) => (l === same ? { ...l, qty: l.qty + line.qty } : l)) : [...lines, line];
  if (!same && lines.length >= MAX_LINES) return { lines: [...lines], result: "too_many_lines" };
  if (totalQty(next) > MAX_QTY_TOTAL || next.some((l) => l.qty > MAX_QTY_PER_LINE))
    return { lines: [...lines], result: "too_many_items" };
  return { lines: next, result: "ok" };
}

/** Sets a quantity; zero or less removes the line, above the limits is refused (the lines stay as they were). */
export function setQty(lines: readonly CartLine[], key: string, qty: number): CartLine[] {
  if (qty <= 0) return lines.filter((l) => l.key !== key);
  const next = lines.map((l) => (l.key === key ? { ...l, qty } : l));
  return qty > MAX_QTY_PER_LINE || totalQty(next) > MAX_QTY_TOTAL ? [...lines] : next;
}

/** The request body: ids, quantities, options and notes. Never a price. */
export function orderBody(
  id: string,
  lines: readonly CartLine[],
  name: string,
  note: string,
): Schemas["PublicQrOrderInput"] {
  const customer = name.trim().slice(0, MAX_NAME);
  const text = note.trim().slice(0, MAX_ORDER_NOTE);
  return {
    id,
    ...(customer ? { customer_name: customer } : {}),
    ...(text ? { note: text } : {}),
    lines: lines.map((l) => ({
      variant_id: l.variant_id,
      qty: l.qty,
      modifier_ids: [...l.modifier_ids],
      ...(l.note.trim() ? { note: l.note.trim().slice(0, MAX_LINE_NOTE) } : {}),
    })),
  };
}

/** The address printed in the QR of a table: `<origin>/pesan/<token>`. */
export function orderUrl(origin: string, token: string): string {
  return `${origin.replace(/\/+$/, "")}/pesan/${token}`;
}

/** Products of one category (null: the ones without a category), in menu order. */
export function inCategory(menu: Menu, categoryId: string | null): MenuProduct[] {
  return menu.products.filter((p) => (p.category_id ?? null) === categoryId);
}
