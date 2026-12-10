// Pure helpers of the Komisi staf pages (PAR-09): percent <-> basis points, and the same rounding the
// server uses (docs/specs/modules/staff-commission.md rule 11) so the page can show a preview.

/** Basis points as the percent a person types: 250 -> "2,5", 1000 -> "10", 5 -> "0,05". */
export function percentText(bp: number): string {
  const whole = Math.trunc(bp / 100);
  const frac = String(bp % 100)
    .padStart(2, "0")
    .replace(/0+$/, "");
  return frac === "" ? String(whole) : `${whole},${frac}`;
}

/**
 * What a person typed as a percent, in basis points: "2,5" or "2.5" -> 250. At most two decimals, 0 to
 * 100 inclusive; anything else (empty, text, negative, more decimals) is null.
 */
export function parsePercent(text: string): number | null {
  const t = text.trim().replace("%", "").trim().replace(",", ".");
  const m = /^(\d{1,3})(?:\.(\d{1,2}))?$/.exec(t);
  if (!m) return null;
  const bp = Number(m[1]) * 100 + Number((m[2] ?? "").padEnd(2, "0"));
  return bp <= 10000 ? bp : null;
}

/** Commission of `base` rupiah at `rateBp`: half up, whole rupiah (rule 11). Matches the server's `Commission`. */
export function commissionOf(base: number, rateBp: number): number {
  if (base <= 0 || rateBp <= 0) return 0;
  return Number((BigInt(base) * BigInt(rateBp) + 5000n) / 10000n);
}

/** First and last day of the month of `day` (`YYYY-MM-DD`), the last one capped at `day` itself. */
export function monthToDate(day: string): { from: string; to: string } {
  return { from: `${day.slice(0, 7)}-01`, to: day };
}

/** The first and last day of the month before the one of `day`. */
export function lastMonth(day: string): { from: string; to: string } {
  const at = new Date(`${day.slice(0, 7)}-01T12:00:00Z`);
  const last = new Date(at.getTime() - 24 * 3600 * 1000);
  const first = new Date(Date.UTC(last.getUTCFullYear(), last.getUTCMonth(), 1, 12));
  return { from: first.toISOString().slice(0, 10), to: last.toISOString().slice(0, 10) };
}

/** Whole days between two `YYYY-MM-DD` days, inclusive of both. */
export function daysInclusive(from: string, to: string): number {
  return Math.round((Date.parse(`${to}T12:00:00Z`) - Date.parse(`${from}T12:00:00Z`)) / 86_400_000) + 1;
}

export const MAX_RANGE_DAYS = 366;
