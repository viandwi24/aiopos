// Stock count (opname, CORE-29 rules 2 and 3): the rows to count at one outlet, what is typed but not saved yet,
// the progress, and the review of differences. The server works out `system_qty` and `difference` (stock at the
// moment the count started); this file never does, it only sums what the server said.
import type { StockCount, StockCountLine, StockLevel } from "./api.js";
import { itemName } from "./levels.js";
import { fromApi, inputText, parseQty, toApi } from "./qty.js";

export interface CountRow {
  variant_id: string;
  name: string;
  sku: string;
  /** What the server holds for this count, in the API's text; null = not counted. */
  saved: string | null;
}

/**
 * Every tracked variant of the outlet, plus lines of variants no longer listed (archived since), sorted by name.
 * The levels are those of the count's outlet only.
 */
export function countRows(levels: readonly StockLevel[], lines: readonly StockCountLine[]): CountRow[] {
  const byId = new Map<string, CountRow>();
  for (const level of levels)
    byId.set(level.variant_id, {
      variant_id: level.variant_id,
      name: itemName(level),
      sku: level.sku,
      saved: null,
    });
  for (const line of lines) {
    const row = byId.get(line.variant_id);
    if (row) row.saved = line.counted_qty;
    else
      byId.set(line.variant_id, {
        variant_id: line.variant_id,
        name: itemName(line),
        sku: line.sku,
        saved: line.counted_qty,
      });
  }
  return [...byId.values()].sort((a, b) => a.name.localeCompare(b.name, "id"));
}

/** The rows a search keeps; `onlyUncounted` hides rows already counted (saved or typed). */
export function filterRows(
  rows: readonly CountRow[],
  search: string,
  onlyUncounted: boolean,
  edits: Readonly<Record<string, string>>,
): CountRow[] {
  const words = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  return rows.filter((row) => {
    if (onlyUncounted && (row.saved !== null || (edits[row.variant_id] ?? "").trim() !== "")) return false;
    if (words.length === 0) return true;
    const haystack = `${row.name} ${row.sku}`.toLowerCase();
    return words.every((w) => haystack.includes(w));
  });
}

/** The text an input starts with: the saved count ("12,5"), or empty. */
export function shownText(row: CountRow, edits: Readonly<Record<string, string>>): string {
  return edits[row.variant_id] ?? inputText(row.saved);
}

export type EditState = "same" | "changed" | "invalid";

/** Whether a typed value differs from the saved one. Empty on a counted row means "remove this count". */
export function editState(row: CountRow, typed: string | undefined): EditState {
  if (typed === undefined) return "same";
  const parsed = parseQty(typed);
  if (!parsed.ok) {
    if (parsed.reason !== "empty") return "invalid";
    return row.saved === null ? "same" : "changed";
  }
  return fromApi(row.saved) === parsed.milli ? "same" : "changed";
}

export interface PendingLine {
  variant_id: string;
  counted_qty: string | null;
}

/** The lines to send: each changed, valid edit (null removes a count). Invalid ones stay for the person to fix. */
export function pendingLines(
  rows: readonly CountRow[],
  edits: Readonly<Record<string, string>>,
): PendingLine[] {
  const lines: PendingLine[] = [];
  for (const row of rows) {
    const typed = edits[row.variant_id];
    if (editState(row, typed) !== "changed" || typed === undefined) continue;
    const parsed = parseQty(typed);
    lines.push({ variant_id: row.variant_id, counted_qty: parsed.ok ? toApi(parsed.milli) : null });
  }
  return lines;
}

/** Variant ids whose typed text is not a quantity. */
export function invalidEdits(
  rows: readonly CountRow[],
  edits: Readonly<Record<string, string>>,
): Set<string> {
  return new Set(
    rows.filter((row) => editState(row, edits[row.variant_id]) === "invalid").map((r) => r.variant_id),
  );
}

/** Rows counted, typed edits included (a typed empty value on a counted row is not counted any more). */
export function progress(
  rows: readonly CountRow[],
  edits: Readonly<Record<string, string>>,
): { done: number; total: number } {
  let done = 0;
  for (const row of rows) {
    const typed = edits[row.variant_id];
    if (typed === undefined ? row.saved !== null : parseQty(typed).ok) done++;
  }
  return { done, total: rows.length };
}

/**
 * After a save, the edits that still matter: an edit equal to what the server now holds is dropped, one typed
 * while the save was on its way is kept.
 */
export function settleEdits(
  rows: readonly CountRow[],
  edits: Readonly<Record<string, string>>,
): Record<string, string> {
  const next: Record<string, string> = {};
  const byId = new Map(rows.map((r) => [r.variant_id, r]));
  for (const [id, typed] of Object.entries(edits)) {
    const row = byId.get(id);
    if (row && editState(row, typed) !== "same") next[id] = typed;
  }
  return next;
}

export interface ReviewSummary {
  lines: number;
  /** Counted more than the system had. */
  plus: number;
  minus: number;
  same: number;
}

export function reviewSummary(lines: readonly StockCountLine[]): ReviewSummary {
  let plus = 0;
  let minus = 0;
  let same = 0;
  for (const line of lines) {
    const diff = fromApi(line.difference) ?? 0;
    if (diff > 0) plus++;
    else if (diff < 0) minus++;
    else same++;
  }
  return { lines: lines.length, plus, minus, same };
}

/** Lines for the review table: differences first (largest first), then the rest by name. */
export function reviewLines(lines: readonly StockCountLine[], onlyDiff: boolean): StockCountLine[] {
  const size = (l: StockCountLine) => Math.abs(fromApi(l.difference) ?? 0);
  return lines
    .filter((l) => !onlyDiff || size(l) !== 0)
    .sort((a, b) => size(b) - size(a) || itemName(a).localeCompare(itemName(b), "id"));
}

/** The draft of an outlet among counts read from the server, if any. */
export function draftOf(counts: readonly StockCount[], outletId: string): StockCount | null {
  return counts.find((c) => c.status === "draft" && c.outlet_id === outletId) ?? null;
}
