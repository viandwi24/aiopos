// Discount rules on the device (CORE-12): what a discount may be, the base it is measured against, and whether
// the giver's own limit covers it. Sizes come from `discountBp` / `discountWithinLimit` in @pos/contracts (twins
// of the server's money.DiscountBP, vectors V6, V7, V10); nothing here computes an amount of money itself.

import { computeOrder, type Discount, discountBp, discountWithinLimit } from "@pos/contracts";
import type { Row } from "@pos/sync";
import { activeLines, totals } from "./cart";
import type { Cart, CartDiscount, DiscountPreset } from "./types";

/**
 * The reason of a discount made by a module's own rules (promo, redeemed points) starts with this, and the server
 * verifies every such discount (`sales/api.DiscountVerifier`). The device needs no supervisor PIN for it only when
 * it came through the module host (`CartDiscount.module`); the prefix alone proves nothing, so a reason typed in
 * the manual discount sheet that starts with it is refused (`reserved_reason`).
 */
export const MODULE_DISCOUNT_PREFIX = "modul:";
export const hasModulePrefix = (reason: string | null | undefined): boolean =>
  typeof reason === "string" && reason.trim().toLowerCase().startsWith(MODULE_DISCOUNT_PREFIX);

/** apps/api sales payload: reason at most 200 characters. */
export const MAX_REASON = 200;
export const MAX_PERCENT_BP = 10_000;

export interface DiscountInput {
  kind: "percent" | "amount";
  /** percent: basis points (1.000 = 10%); amount: rupiah. */
  value: number;
  reason: string;
}

export type DiscountTarget = { line: string } | "order";

export type DiscountProblem =
  | "value"
  | "over_base"
  | "reason_too_long"
  | "no_line"
  | "reason_required"
  | "reserved_reason";

/** The base a discount is measured against: line gross for a line, subtotal (after line discounts) for the order. */
export function discountBase(cart: Cart, target: DiscountTarget): number | null {
  const t = totals(cart);
  if (target === "order") return t.subtotal;
  const idx = activeLines(cart).findIndex((l) => l.id === target.line);
  return idx < 0 ? null : t.lines[idx].gross;
}

export function asDiscount(input: Pick<DiscountInput, "kind" | "value">): Discount {
  return input.kind === "percent"
    ? { kind: "percent", value: input.value }
    : { kind: "amount", value: input.value };
}

/** What is wrong before anything is written, or null. `needsApproval` makes the reason required (rule 4). */
export function checkDiscount(
  input: DiscountInput,
  base: number | null,
  needsApproval: boolean,
  viaModule = false,
): DiscountProblem | null {
  if (base === null) return "no_line";
  if (!viaModule && hasModulePrefix(input.reason)) return "reserved_reason";
  if (!Number.isSafeInteger(input.value) || input.value < 1) return "value";
  if (input.kind === "percent" && input.value > MAX_PERCENT_BP) return "value";
  // Rule 5: a discount never makes the line (or the order) negative. computeOrder would cut it; we say so instead.
  if (input.kind === "amount" && input.value > base) return "over_base";
  if ([...input.reason.trim()].length > MAX_REASON) return "reason_too_long";
  if (needsApproval && input.reason.trim() === "") return "reason_required";
  return null;
}

/** Size of the discount in basis points: the minimum limit an approver must have. */
export function requiredBp(input: Pick<DiscountInput, "kind" | "value">, base: number): number {
  return discountBp(asDiscount(input), base);
}

/** True when the giver's own `discount_limit_bp` covers it; otherwise a supervisor PIN is needed (CORE-07). */
export function withinLimit(
  input: Pick<DiscountInput, "kind" | "value">,
  base: number,
  limitBp: number,
): boolean {
  return discountWithinLimit(asDiscount(input), base, limitBp);
}

/**
 * Discounts of the cart that are no longer covered: the giver's limit does not reach the current size and the
 * approval (if any) was for a smaller one. An amount discount grows in basis points when the base shrinks
 * (fewer items), so this is asked again before payment.
 */
export function uncovered(cart: Cart, limitOf: (membershipId: string) => number): CartDiscount[] {
  const out: CartDiscount[] = [];
  const check = (d: CartDiscount | null | undefined, base: number | null) => {
    if (!d || base === null || d.module) return;
    const bp = requiredBp(d, base);
    if (bp <= limitOf(d.created_by)) return;
    if (d.approval && (d.approved_bp ?? 0) >= bp) return;
    out.push(d);
  };
  for (const l of activeLines(cart)) check(l.discount, discountBase(cart, { line: l.id }));
  check(cart.discount, discountBase(cart, "order"));
  return out;
}

/** "10%" or "Rp5.000" style value text lives in the screen; this gives percent digits: 1250 bp → "12,5". */
export function percentText(bp: number): string {
  const whole = Math.trunc(bp / 100);
  const frac = String(bp % 100)
    .padStart(2, "0")
    .replace(/0+$/, "");
  return frac === "" ? `${whole}` : `${whole},${frac}`;
}

/** Text typed as a percentage ("12,5" or "12.5") to basis points, or null. At most two decimals. */
export function parsePercent(text: string): number | null {
  const m = /^(\d{1,3})(?:[.,](\d{1,2}))?$/.exec(text.trim());
  if (!m) return null;
  const bp = Number(m[1]) * 100 + Number((m[2] ?? "").padEnd(2, "0"));
  return bp >= 1 && bp <= MAX_PERCENT_BP ? bp : null;
}

/** What the discount takes off `base`, from computeOrder (an amount is cut to the base, a percent rounds half up). */
export function previewAmount(input: Pick<DiscountInput, "kind" | "value">, base: number): number {
  if (!Number.isSafeInteger(input.value) || input.value < 1 || base <= 0) return 0;
  return computeOrder({ lines: [{ unit_price: base, qty_milli: 1000, discount: asDiscount(input) }] })
    .lines[0].line_discount;
}

// --- ready-made discounts (PAR-02) ---
// A preset only pre-fills the discount dialog: kind, value and a reason. What it takes off, the limit of the giver and
// the supervisor PIN are exactly those of a typed discount, so nothing below computes an amount of money.

/** Local table of the sync entity `discount_preset`. */
export const DISCOUNT_PRESETS_TABLE = "discount_presets";

/** Reason of a discount made from a preset. It gives no authority: the server judges it as any manual discount. */
export const PRESET_REASON_PREFIX = "preset:";

/** Enabled presets by `sort`, then name. Rows marked archived (switched off or archived by the owner) are left out. */
export function readDiscountPresets(rows: ReadonlyArray<Row>): DiscountPreset[] {
  const out: DiscountPreset[] = [];
  for (const r of rows) {
    if (r.archived_at) continue;
    const kind = r.kind === "percent" || r.kind === "amount" ? r.kind : null;
    const scope = r.scope === "order" || r.scope === "line" || r.scope === "both" ? r.scope : null;
    if (!kind || !scope || typeof r.name !== "string" || r.name === "") continue;
    if (typeof r.value !== "number" || !Number.isSafeInteger(r.value) || r.value < 1) continue;
    if (kind === "percent" && r.value > MAX_PERCENT_BP) continue;
    out.push({
      id: r.id,
      name: r.name,
      kind,
      value: r.value,
      scope,
      sort: typeof r.sort === "number" ? r.sort : 0,
    });
  }
  return out.sort((a, b) => a.sort - b.sort || a.name.localeCompare(b.name, "id"));
}

/** The presets the dialog offers for this target (a line or the order). Empty list = the dialog is as before. */
export function presetsFor(presets: ReadonlyArray<DiscountPreset>, target: DiscountTarget): DiscountPreset[] {
  const where = target === "order" ? "order" : "line";
  return presets.filter((p) => p.scope === "both" || p.scope === where);
}

/** The discount a preset pre-fills: same kind and value, reason `preset:<name>` (cut to the reason limit). */
export function presetInput(p: Pick<DiscountPreset, "name" | "kind" | "value">): DiscountInput {
  const reason = [...`${PRESET_REASON_PREFIX}${p.name}`].slice(0, MAX_REASON).join("");
  return { kind: p.kind, value: p.value, reason };
}
