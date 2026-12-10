// How report figures are shown and ordered. Amounts are read from the server and only formatted here: nothing
// adds rupiah up. A figure the server hides (null) is drawn as "—" with a reason, never as zero.
import { formatIDR } from "@pos/ui";
import { dateIn } from "../time.js";

/** The dash drawn for a figure the server left out (U+2014). */
export const HIDDEN = "—";
const MINUS = "−";

export type Tone = "negative" | "positive" | "plain" | "hidden";

export interface Shown {
  text: string;
  tone: Tone;
}

/** Rupiah for a report cell: `Rp12.500`, `−Rp3.000` (negative, U+2212), or "—" for a hidden figure. */
export function money(value: number | null | undefined, opts: { compact?: boolean } = {}): Shown {
  if (value === null || value === undefined || !Number.isSafeInteger(value))
    return { text: HIDDEN, tone: "hidden" };
  return {
    text: formatIDR(value, { compact: opts.compact ?? false }),
    tone: value < 0 ? "negative" : "plain",
  };
}

/** A variance: below zero is short (negative), above is over (shown with "+"), zero is plain. */
export function signedMoney(value: number | null | undefined): Shown {
  const shown = money(value);
  if (shown.tone === "hidden" || value === 0 || value === null || value === undefined) return shown;
  return value > 0 ? { text: `+${shown.text}`, tone: "positive" } : shown;
}

/** A count with Indonesian grouping: `1.250`. */
export function count(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return HIDDEN;
  const sign = value < 0 ? MINUS : "";
  return `${sign}${String(Math.abs(Math.trunc(value))).replace(/\B(?=(\d{3})+(?!\d))/g, ".")}`;
}

/** A decimal quantity from the server ("12.5", "3.000") in Indonesian: `12,5`, `3`. Text in, text out. */
export function quantity(value: string | null | undefined): string {
  if (value === null || value === undefined || value.trim() === "") return HIDDEN;
  const match = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value.trim());
  if (!match) return value;
  const [, sign, whole = "0", frac = ""] = match;
  const digits = whole.replace(/^0+(?=\d)/, "").replace(/\B(?=(\d{3})+(?!\d))/g, ".");
  const decimals = frac.replace(/0+$/, "");
  const text = decimals ? `${digits},${decimals}` : digits;
  return sign && text !== "0" ? `${MINUS}${text}` : text;
}

/** A business-local day (`YYYY-MM-DD`) as "9 Des 2026". */
export function day(value: string | null | undefined): string {
  if (!value) return HIDDEN;
  return dateIn(`${value}T12:00:00Z`, "UTC") || value;
}

/** "9 Des 2026" or "1 Des 2026 – 9 Des 2026" for a range. */
export function rangeText(from: string, to: string): string {
  return from === to ? day(from) : `${day(from)} – ${day(to)}`;
}

// --- Sorting ------------------------------------------------------------------------------------------------

export type SortValue = string | number | null | undefined;
export type SortDir = "asc" | "desc";

/** Compares two cell values; hidden (null) values always go last, whatever the direction. */
export function compareValues(a: SortValue, b: SortValue, dir: SortDir): number {
  const aNone = a === null || a === undefined || a === "";
  const bNone = b === null || b === undefined || b === "";
  if (aNone || bNone) return aNone === bNone ? 0 : aNone ? 1 : -1;
  const sign = dir === "asc" ? 1 : -1;
  if (typeof a === "number" && typeof b === "number") return (a - b) * sign;
  return String(a).localeCompare(String(b), "id", { numeric: true, sensitivity: "base" }) * sign;
}

/** A sorted copy; equal rows keep their server order. */
export function sortRows<T>(rows: readonly T[], value: (row: T) => SortValue, dir: SortDir): T[] {
  return rows
    .map((row, i) => ({ row, i }))
    .sort((x, y) => compareValues(value(x.row), value(y.row), dir) || x.i - y.i)
    .map((x) => x.row);
}

/** The next sort after a click on a column: a new column starts in its natural direction, the same one flips. */
export function nextSort(
  current: { key: string; dir: SortDir } | null,
  key: string,
  natural: SortDir,
): { key: string; dir: SortDir } {
  if (current?.key !== key) return { key, dir: natural };
  return { key, dir: current.dir === "asc" ? "desc" : "asc" };
}

/** A decimal quantity text as a number, for ordering only (never for money). */
export function quantityValue(value: string | null | undefined): number | null {
  if (!value) return null;
  const n = Number(value);
  return Number.isFinite(n) ? n : null;
}

// --- Charts -------------------------------------------------------------------------------------------------

export interface Bar {
  label: string;
  value: number;
  /** Share of the largest magnitude, 0..1, for the bar width. */
  share: number;
  negative: boolean;
}

/** Bars scaled to the largest magnitude; a negative bar keeps its size and is marked. */
export function bars(items: readonly { label: string; value: number }[]): Bar[] {
  const max = Math.max(0, ...items.map((i) => Math.abs(i.value)));
  return items.map((i) => ({
    label: i.label,
    value: i.value,
    share: max === 0 ? 0 : Math.abs(i.value) / max,
    negative: i.value < 0,
  }));
}

/** The `n` items with the largest values, largest first (ties keep server order). */
export function topBy<T>(rows: readonly T[], value: (row: T) => number, n: number): T[] {
  return sortRows(rows, value, "desc").slice(0, n);
}

/** Percent of a part in a whole for a label, one decimal with a comma: `42,5%`. */
export function percent(part: number, whole: number): string {
  if (whole <= 0) return "0%";
  const tenths = Math.round((part * 1000) / whole);
  const whole10 = Math.trunc(tenths / 10);
  const frac = Math.abs(tenths % 10);
  return frac === 0 ? `${whole10}%` : `${whole10},${frac}%`;
}

/** The fixed chart colour of a payment kind (DESIGN 2.5): QRIS first colour, cash second, the rest third. */
export function methodColor(kind: string): string {
  if (kind === "qris") return "var(--chart-1)";
  if (kind === "cash") return "var(--chart-2)";
  return "var(--chart-3)";
}
