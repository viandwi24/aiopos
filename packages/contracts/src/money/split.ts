// Split bill (CORE-15). Mirrors apps/api/internal/core/sales/money/split.go.
// Rules: docs/architecture/data-model.md section 4.6. Contract: test vectors with "split_items",
// "split_equal" or "split_checks" in packages/contracts/test-vectors/money.

import { allocate, computeOrder, type OrderInput, type OrderResult } from "./money";

/**
 * Divide `total` into `n` parts for "bagi rata": each part is total/n rounded down to whole rupiah,
 * the remainder goes to the last part (CORE-15 rule 4). The parts always add up to `total`. Each
 * part is one payment on the same order. n < 1 returns [].
 */
export function splitEqual(total: number, n: number): number[] {
  if (!Number.isSafeInteger(n) || n < 1) return [];
  const t = BigInt(Math.max(total, 0));
  const each = t / BigInt(n);
  const parts = Array.from({ length: n }, () => Number(each));
  parts[n - 1] = Number(t - each * BigInt(n - 1));
  return parts;
}

/** How much of one parent line (by index) goes into a part. */
export interface SplitLine {
  line: number;
  qty_milli: number;
}

/** One child order of a per-item split. */
export interface SplitPart {
  lines: SplitLine[];
}

/** Why a per-item split is refused; "" when it is valid. Same codes as Go. */
export type SplitCheck =
  | ""
  | "too_few_parts"
  | "empty_part"
  | "bad_line"
  | "not_all_assigned"
  | "fraction"
  | "has_discounts";

/**
 * Whether `parts` is a valid per-item split of `parent`: at least two parts, every line fully
 * assigned, a line cut only into whole units (a weighed quantity moves whole), and no discounts on
 * the parent (discounts are given when a part is paid). Mirrors money.CheckSplit.
 */
export function checkSplit(parent: OrderInput, parts: ReadonlyArray<SplitPart>): SplitCheck {
  if (parts.length < 2) return "too_few_parts";
  if (parent.order_discount || parent.lines.some((l) => l.discount)) return "has_discounts";
  const taken = parent.lines.map(() => 0);
  for (const p of parts) {
    if (p.lines.length === 0) return "empty_part";
    for (const sl of p.lines) {
      if (!Number.isInteger(sl.line) || sl.line < 0 || sl.line >= parent.lines.length || sl.qty_milli <= 0) {
        return "bad_line";
      }
      const whole = parent.lines[sl.line].qty_milli;
      if (sl.qty_milli !== whole && (sl.qty_milli % 1000 !== 0 || whole % 1000 !== 0)) return "fraction";
      taken[sl.line] += sl.qty_milli;
    }
  }
  return parent.lines.every((l, i) => taken[i] === l.qty_milli) ? "" : "not_all_assigned";
}

/**
 * One child of a per-item split: its input and totals. The server stores the child's
 * `rounding_adjust` (entity `open_order`); paying the child computes with it.
 */
export interface SplitChild {
  input: OrderInput;
  result: OrderResult;
}

/**
 * Children of a valid per-item split (`checkSplit` returned ""). Each child is computed on its own
 * with the parent's rates; the difference to the parent's total (rounding per child) is spread over
 * the children as `rounding_adjust` with `allocate`, weighted by each child's total (largest
 * remainder, ties to the earlier child; equal weights when every child is zero). No child goes below
 * zero and the children's totals add up to the parent's total exactly (ADR 0022).
 * Mirrors money.SplitItems.
 */
export function splitItems(parent: OrderInput, parts: ReadonlyArray<SplitPart>): SplitChild[] {
  const want = computeOrder(parent).total;
  const children = parts.map((p) => {
    const input: OrderInput = {
      ...parent,
      order_discount: undefined,
      rounding_adjust: undefined,
      lines: p.lines.map((sl) => ({
        ...parent.lines[sl.line],
        qty_milli: sl.qty_milli,
        discount: undefined,
      })),
    };
    return { input, result: computeOrder(input) };
  });
  const sum = children.reduce((s, c) => s + c.result.total, 0);
  const diff = want - sum;
  if (diff === 0 || children.length === 0) return children;
  const weights = children.map((c) => BigInt(sum === 0 ? 1 : c.result.total));
  const sign = diff < 0 ? -1 : 1;
  allocate(BigInt(Math.abs(diff)), weights).forEach((share, i) => {
    if (share === 0n) return;
    const input = { ...children[i].input, rounding_adjust: sign * Number(share) };
    children[i] = { input, result: computeOrder(input) };
  });
  return children;
}
