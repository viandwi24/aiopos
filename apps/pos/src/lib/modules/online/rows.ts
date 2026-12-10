// The local copy of the two sync entities of the module sales.online_orders (docs/specs/modules/sales-online-orders.md):
// `online_channel` (name, settlement method, price per variant) and `online_inbound` (orders a provider sent that wait
// for the cashier). Pure: no storage, no screen. The core imports only this file (the store opens the tables,
// `modules/apply.ts` writes them); the components of the module load lazily.
import type { Change, LocalStore, Row } from "@pos/sync";

export const ONLINE_KEY = "sales.online_orders";
export const CHANNELS_TABLE = "online_channels";
export const INBOUND_TABLE = "online_inbound";
export const ONLINE_TABLES = [CHANNELS_TABLE, INBOUND_TABLE];
/** Sync entity names and mutation types (offline-sync.md). */
export const CHANNEL_ENTITY = "online_channel";
export const INBOUND_ENTITY = "online_inbound";
export const TAG_MUTATION = "online.orders.tag" as const;
export const DECIDE_MUTATION = "online.orders.decide" as const;

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);

export interface ChannelRow extends Row {
  name: string;
  payment_method_code: string | null;
  sort: number;
  /** variant id to the channel's price in rupiah. */
  prices: Record<string, number>;
  archived_at: string | null;
}

export interface InboundLine {
  name: string;
  sku: string;
  variant_id: string | null;
  qty_milli: number;
  unit_price: number;
}

export interface InboundRow extends Row {
  channel_id: string;
  external_ref: string | null;
  customer_name: string | null;
  note: string | null;
  lines: InboundLine[];
  total: number;
  received_at: string;
  archived_at: string | null;
}

/** The `online_channel` entity as a row; null when it cannot be read safely. */
export function readChannel(id: string, d: unknown): ChannelRow | null {
  if (!isData(d)) return null;
  const name = text(d.name);
  if (!name) return null;
  const prices: Record<string, number> = {};
  if (isData(d.prices)) {
    for (const [variant, price] of Object.entries(d.prices)) {
      const p = int(price);
      if (p !== null && p >= 0) prices[variant] = p;
    }
  }
  return {
    id,
    name,
    payment_method_code: text(d.payment_method_code),
    sort: int(d.sort) ?? 0,
    prices,
    archived_at: null,
  };
}

/** The `online_inbound` entity as a row; null when a line cannot be read (a half-read order is never shown). */
export function readInbound(id: string, d: unknown): InboundRow | null {
  if (!isData(d) || !Array.isArray(d.lines)) return null;
  const channel = text(d.channel_id);
  const total = int(d.total);
  if (!channel || total === null) return null;
  const lines: InboundLine[] = [];
  for (const l of d.lines) {
    if (!isData(l)) return null;
    const name = text(l.name);
    const qty = int(l.qty_milli);
    const price = int(l.unit_price);
    if (!name || qty === null || qty <= 0 || price === null || price < 0) return null;
    lines.push({
      name,
      sku: typeof l.sku === "string" ? l.sku : "",
      variant_id: text(l.variant_id),
      qty_milli: qty,
      unit_price: price,
    });
  }
  return {
    id,
    channel_id: channel,
    external_ref: text(d.external_ref),
    customer_name: text(d.customer_name),
    note: text(d.note),
    lines,
    total,
    received_at: text(d.received_at) ?? "",
    archived_at: null,
  };
}

/** "unknown": not an entity of this module, "bad": a malformed row (skipped), "ok": applied. */
export async function applyOnlineChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: (table: string, row: Row) => void,
): Promise<"unknown" | "bad" | "ok"> {
  const table =
    c.entity === CHANNEL_ENTITY ? CHANNELS_TABLE : c.entity === INBOUND_ENTITY ? INBOUND_TABLE : null;
  if (!table) return "unknown";
  if (c.op === "archive") {
    // An archived channel leaves the till; a decided incoming order leaves the list.
    put(table, { ...((await store.get(table, id)) ?? { id }), id, archived_at: stamp });
    return "ok";
  }
  const row = table === CHANNELS_TABLE ? readChannel(id, data) : readInbound(id, data);
  if (!row) return "bad";
  put(table, row);
  return "ok";
}
