// The floor as the cashier shows it: the pulled tables with this device's own waiting `fnb.tables.set` mutations
// laid over them (the same idea as open bills in `openbill-repo.ts`), grouped by area. Pure.
import type { Mutation } from "@pos/sync";
import { MAX_TABLES_PER_BILL, SET_TABLES, type TableBill, type TableRow } from "./rows.js";

/** What the outbox still has to tell the server: the final list of tables of one bill. */
export interface PendingSet {
  order_id: string;
  table_ids: string[];
}

/** The waiting `fnb.tables.set` mutations, oldest first. A payload that is not readable is skipped. */
export function pendingSets(mutations: ReadonlyArray<Mutation>): PendingSet[] {
  const out: PendingSet[] = [];
  for (const m of mutations) {
    if (m.type !== SET_TABLES) continue;
    const p = m.payload as { order_id?: unknown; table_ids?: unknown };
    if (typeof p.order_id !== "string" || !Array.isArray(p.table_ids)) continue;
    out.push({
      order_id: p.order_id,
      table_ids: p.table_ids.filter((t): t is string => typeof t === "string"),
    });
  }
  return out;
}

export interface FloorTable {
  id: string;
  name: string;
  area_id: string | null;
  area_name: string | null;
  seats: number | null;
  sort: number;
  bills: TableBill[];
}

export type TableStatus = "free" | "occupied";
export const statusOf = (t: Pick<FloorTable, "bills">): TableStatus =>
  t.bills.length > 0 ? "occupied" : "free";

/**
 * The tables with their bills: the pulled rows, then each waiting set replaces where its bill sits. Bills that are not
 * in `openIds` (paid, voided or split on this device and not yet pulled) are dropped, so a table frees at once when
 * the cashier closes its bill, even offline. Archived tables are left out.
 */
export function overlay(
  tables: ReadonlyArray<TableRow>,
  pending: ReadonlyArray<PendingSet>,
  openIds: ReadonlySet<string>,
): FloorTable[] {
  const live = tables.filter((t) => !t.archived_at);
  const bills = new Map<string, TableBill[]>(live.map((t) => [t.id, t.bills.map((b) => ({ ...b }))]));
  for (const set of pending) {
    for (const list of bills.values()) {
      const at = list.findIndex((b) => b.order_id === set.order_id);
      if (at >= 0) list.splice(at, 1);
    }
    set.table_ids.forEach((id, i) => {
      bills.get(id)?.push({ order_id: set.order_id, role: i === 0 ? "main" : "joined" });
    });
  }
  return live
    .map((t) => ({
      id: t.id,
      name: t.name,
      area_id: t.area_id,
      area_name: t.area_name,
      seats: t.seats,
      sort: t.sort,
      bills: (bills.get(t.id) ?? []).filter((b) => openIds.has(b.order_id)),
    }))
    .sort((a, b) => a.sort - b.sort || a.name.localeCompare(b.name, "id") || a.id.localeCompare(b.id));
}

export interface AreaGroup {
  /** The area id, or "" for tables without an area. */
  key: string;
  name: string | null;
  tables: FloorTable[];
}

/** Tables by area in the order of their first table; those without an area come last. */
export function groupByArea(tables: ReadonlyArray<FloorTable>): AreaGroup[] {
  const groups = new Map<string, AreaGroup>();
  for (const t of tables) {
    const key = t.area_id ?? "";
    let g = groups.get(key);
    if (!g) {
      g = { key, name: t.area_name, tables: [] };
      groups.set(key, g);
    }
    g.tables.push(t);
  }
  return [...groups.values()].sort((a, b) => (a.key === "" ? 1 : 0) - (b.key === "" ? 1 : 0));
}

/** The tables a bill sits on, where the guests were seated first. */
export function tablesOfBill(tables: ReadonlyArray<FloorTable>, orderId: string): FloorTable[] {
  const rank = (t: FloorTable) => (t.bills.find((b) => b.order_id === orderId)?.role === "main" ? 0 : 1);
  return tables.filter((t) => t.bills.some((b) => b.order_id === orderId)).sort((a, b) => rank(a) - rank(b));
}

/** The label of a bill on tables: "Meja 3", "Meja 3 + Meja 4". The server allows 200 characters. */
export function tableLabel(names: ReadonlyArray<string>): string {
  return names.join(" + ").slice(0, 200);
}

/** The next list when `id` is tapped while joining: added at the end, or taken off; never over the server's limit. */
export function toggleJoined(ids: ReadonlyArray<string>, id: string): string[] {
  if (ids.includes(id)) return ids.filter((x) => x !== id);
  return ids.length >= MAX_TABLES_PER_BILL ? [...ids] : [...ids, id];
}
