// The local copy of the `fnb_table` sync entity (module fnb.tables, docs/specs/modules/fnb-tables.md). Pure: no
// storage, no screen. The core imports only this file (the store opens the table, `sync/apply.ts` writes it), so it
// stays tiny; the components of the module load lazily.
import type { Row } from "@pos/sync";

export const TABLES_TABLE = "fnb_tables";
/** Sync entity name and mutation type of the module. */
export const TABLE_ENTITY = "fnb_table";
export const SET_TABLES = "fnb.tables.set";
/** The server refuses more tables than this on one bill. */
export const MAX_TABLES_PER_BILL = 6;

export interface TableBill {
  order_id: string;
  role: "main" | "joined";
}

export interface TableRow extends Row {
  name: string;
  area_id: string | null;
  area_name: string | null;
  seats: number | null;
  sort: number;
  bills: TableBill[];
  archived_at: string | null;
}

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);

/** The `fnb_table` entity (or a stored row) as a table; null when it cannot be read safely. */
export function readTable(id: string, d: unknown): TableRow | null {
  if (!isData(d)) return null;
  const name = text(d.name);
  if (!name) return null;
  const bills: TableBill[] = [];
  if (Array.isArray(d.bills)) {
    for (const b of d.bills) {
      if (!isData(b)) continue;
      const order = text(b.order_id);
      if (order) bills.push({ order_id: order, role: b.role === "joined" ? "joined" : "main" });
    }
  }
  return {
    id,
    name,
    area_id: text(d.area_id),
    area_name: text(d.area_name),
    seats: int(d.seats),
    sort: int(d.sort) ?? 0,
    bills,
    archived_at: null,
  };
}
