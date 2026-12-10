// Column definitions of a report table: what a cell holds and how it is drawn and ordered. Pages describe
// their columns; `report-table.svelte` draws them as a table on a laptop and as a list of rows on a phone.
import { quantityValue, type SortDir, type SortValue } from "./format.js";

export type ColumnKind = "text" | "money" | "variance" | "count" | "qty" | "day" | "datetime" | "badge";
export type BadgeTone = "success" | "info" | "warning" | "secondary" | "destructive";

export interface Column<T> {
  key: string;
  label: string;
  kind: ColumnKind;
  /** Money and counts are numbers, quantities are decimal text, days are `YYYY-MM-DD`, moments are ISO text. */
  value: (row: T) => string | number | null | undefined;
  /** Shown under a text cell (SKU, outlet). */
  sub?: (row: T) => string;
  /** Badge colour; the text is `value`. */
  tone?: (row: T) => BadgeTone;
  /** Why a null figure is hidden (hover text of "—"). */
  hiddenReason?: string;
  /** On a phone: the row title, or left out (the table on a laptop still has it). */
  mobile?: "title" | "hide";
  sortable?: boolean;
}

/** True for columns drawn right-aligned in mono. */
export function isNumeric(kind: ColumnKind): boolean {
  return kind === "money" || kind === "variance" || kind === "count" || kind === "qty";
}

/** Text columns start A→Z, figures and moments start largest/newest first. */
export function naturalDir(kind: ColumnKind): SortDir {
  return kind === "text" || kind === "badge" ? "asc" : "desc";
}

/** The value a column is ordered by. */
export function sortValue<T>(column: Column<T>, row: T): SortValue {
  const v = column.value(row);
  if (column.kind === "qty") return quantityValue(typeof v === "string" ? v : null);
  return v;
}
