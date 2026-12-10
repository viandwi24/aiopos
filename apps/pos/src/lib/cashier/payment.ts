// Cash payment rules (CORE-16): the quick amounts and the change. Whole rupiah only (hard rule 2: money is an
// integer). No screen and no storage here.

/**
 * Notes that the quick amounts are built from (assumption, see docs/specs/payments.md CORE-16). Coins and Rp2.000 are left out: nobody hands over Rp48.000 on purpose.
 */
export const QUICK_NOTES: ReadonlyArray<number> = [5_000, 10_000, 50_000, 100_000];
/** How many amounts are offered next to "Uang pas". */
export const QUICK_COUNT = 3;
/** Beyond this the numpad refuses more digits anyway; a sale this large is a typing mistake. */
export const MAX_TENDERED = 999_999_999_999;

/**
 * Quick amounts (docs/specs/payments.md CORE-16, rule assumed, to be confirmed by the user): the total rounded
 * up to a multiple of each note; distinct results, smallest first, at most three. Rp47.500 gives 50.000 and
 * 100.000 only. A result equal to the total is left out: "Uang pas" is shown first and already covers it.
 */
export function quickAmounts(total: number): number[] {
  if (!Number.isSafeInteger(total) || total <= 0) return [];
  const found = new Set<number>();
  for (const note of QUICK_NOTES) {
    const up = Math.ceil(total / note) * note;
    if (up > total) found.add(up);
  }
  return [...found].sort((a, b) => a - b).slice(0, QUICK_COUNT);
}

export type CashCheck =
  | { ok: true; amount: number; tendered: number; change: number }
  | { ok: false; reason: "no_total" | "short" | "too_large"; short?: number };

/**
 * What a cash payment of `tendered` does to an order of `total`. A smaller amount cannot close the order as
 * a cash payment (CORE-16 criterion 1); it is the start of a mixed payment, which is a later issue.
 */
export function checkCash(total: number, tendered: number): CashCheck {
  if (!Number.isSafeInteger(total) || total <= 0) return { ok: false, reason: "no_total" };
  if (!Number.isSafeInteger(tendered) || tendered > MAX_TENDERED) return { ok: false, reason: "too_large" };
  if (tendered < total) return { ok: false, reason: "short", short: total - tendered };
  return { ok: true, amount: total, tendered, change: tendered - total };
}
