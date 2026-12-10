// Local rows of the module fnb.kitchen: tickets and stations as the server's pull sends them
// (docs/specs/modules/fnb-kitchen.md, "Sinkron"). A ticket that is done or cancelled arrives as archive.

import type { Change, LocalStore, Row } from "@pos/sync";
import type { Data, ModuleApply, Put } from "../apply.js";

export const TICKETS_TABLE = "fnb_kitchen_tickets";
export const STATIONS_TABLE = "fnb_kitchen_stations";
export const KITCHEN_TABLES = [TICKETS_TABLE, STATIONS_TABLE];
export const KITCHEN_KEY = "fnb.kitchen";

export type TicketStatus = "new" | "ready" | "done";

export interface TicketLine {
  order_line_id: string;
  name: string;
  /** Decimal text from the server: "2.000". */
  qty: string;
  note: string;
  options: string;
}

export interface TicketRow extends Row {
  station_id: string;
  order_id: string;
  order_number: string;
  label: string;
  order_type: string;
  status: TicketStatus;
  resend: boolean;
  created_at: string;
  ready_at: string | null;
  lines: TicketLine[];
  archived_at: string | null;
}

export interface StationRow extends Row {
  name: string;
  printer_name: string;
  auto_print: boolean;
  late_after_min: number;
  is_default: boolean;
  sort: number;
  category_ids: string[];
  archived_at: string | null;
}

const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);

function lineRow(raw: unknown): TicketLine | null {
  if (!isData(raw)) return null;
  const id = text(raw.order_line_id);
  const name = text(raw.name);
  const qty = text(raw.qty);
  if (!id || !name || !qty) return null;
  return {
    order_line_id: id,
    name,
    qty,
    note: typeof raw.note === "string" ? raw.note : "",
    options: typeof raw.options === "string" ? raw.options : "",
  };
}

export function ticketRow(id: string, d: Data): TicketRow | null {
  const station = text(d.station_id);
  const order = text(d.order_id);
  const created = text(d.created_at);
  const status = d.status === "ready" ? "ready" : d.status === "new" ? "new" : null;
  if (!station || !order || !created || !status || !Array.isArray(d.lines)) return null;
  return {
    id,
    station_id: station,
    order_id: order,
    order_number: text(d.order_number) ?? "",
    label: typeof d.label === "string" ? d.label : "",
    order_type: typeof d.order_type === "string" ? d.order_type : "",
    status,
    resend: d.resend === true,
    created_at: created,
    ready_at: text(d.ready_at),
    lines: d.lines.flatMap((l) => {
      const row = lineRow(l);
      return row ? [row] : [];
    }),
    archived_at: null,
  };
}

export function stationRow(id: string, d: Data): StationRow | null {
  const name = text(d.name);
  if (!name) return null;
  const late =
    typeof d.late_after_min === "number" && Number.isSafeInteger(d.late_after_min) ? d.late_after_min : 15;
  return {
    id,
    name,
    printer_name: typeof d.printer_name === "string" ? d.printer_name : "",
    auto_print: d.auto_print === true,
    late_after_min: late >= 1 ? late : 15,
    is_default: d.is_default === true,
    sort: typeof d.sort === "number" ? d.sort : 0,
    category_ids: Array.isArray(d.category_ids)
      ? d.category_ids.filter((c): c is string => typeof c === "string")
      : [],
    archived_at: null,
  };
}

export async function applyKitchenChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: Put,
): Promise<ModuleApply> {
  if (c.entity !== "fnb_kitchen_ticket" && c.entity !== "fnb_kitchen_station") return "unknown";
  const table = c.entity === "fnb_kitchen_ticket" ? TICKETS_TABLE : STATIONS_TABLE;
  if (c.op === "archive") {
    // The row stays (the store has no delete) so the screen can tell "done" from "never seen".
    put(table, { ...((await store.get(table, id)) ?? { id }), id, archived_at: stamp });
    return "ok";
  }
  const row = data && (table === TICKETS_TABLE ? ticketRow(id, data) : stationRow(id, data));
  if (!row) return "bad";
  put(table, row);
  return "ok";
}
