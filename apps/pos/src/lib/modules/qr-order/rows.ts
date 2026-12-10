// The local copy of the sync entity `fnb_qr_order` of the module fnb.qr_order (docs/specs/modules/fnb-qr-order.md):
// orders a guest sent from the QR of a table, waiting for the cashier. Pure: no storage, no screen. The core imports
// only this file (the store opens the table, `modules/apply.ts` writes it); the components of the module load lazily.
import type { Change, LocalStore, Row } from "@pos/sync";
import { readPricing } from "../../cashier/pricing";
import type { Pricing } from "../../cashier/types";

export const QR_ORDER_KEY = "fnb.qr_order";
export const QR_ORDERS_TABLE = "fnb_qr_orders";
export const QR_TABLES = [QR_ORDERS_TABLE];
/** Sync entity name and mutation type (offline-sync.md). */
export const QR_ORDER_ENTITY = "fnb_qr_order";
export const RESOLVE_MUTATION = "fnb.qr_order.resolve" as const;

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);

export interface QrModifier {
  group_id: string;
  group_name: string;
  modifier_id: string;
  name: string;
  price_delta: number;
}

export interface QrLine {
  id: string;
  variant_id: string;
  product_id: string;
  product_name: string;
  variant_name: string;
  category_id: string | null;
  qty: number;
  unit_price: number;
  modifiers: QrModifier[];
  modifiers_total: number;
  tax_exempt: boolean;
  /** The product's fee flag (server-read): flagged fees apply to this line. */
  fee_flag?: boolean;
  note: string;
}

/** A pay-now order that the guest paid by QRIS: the bill the server fixed, the paid intent and its amount. */
export interface QrPay {
  bill_id: string;
  intent_id: string;
  method_code: string;
  total: number;
  /** The pricing block the total was quoted with: the till prices the bill with it, not with its settings now. */
  pricing?: Pricing;
}

export interface QrOrderRow extends Row {
  outlet_id: string;
  /** Null for an order from a kiosk (PKG-02): it has no table, the order is paid at the counter. */
  table_id: string | null;
  table_name: string;
  customer_name: string;
  note: string;
  subtotal: number;
  created_at: string;
  lines: QrLine[];
  /** Null for an order paid at the till; set only once the guest has paid (the server sends no unpaid pay-now order). */
  pay: QrPay | null;
  archived_at: string | null;
}

function readModifier(d: unknown): QrModifier | null {
  if (!isData(d)) return null;
  const group = text(d.group_id);
  const modifier = text(d.modifier_id);
  const delta = int(d.price_delta);
  if (!group || !modifier || delta === null) return null;
  return {
    group_id: group,
    group_name: typeof d.group_name === "string" ? d.group_name : "",
    modifier_id: modifier,
    name: typeof d.name === "string" ? d.name : "",
    price_delta: delta,
  };
}

function readLine(d: unknown): QrLine | null {
  if (!isData(d)) return null;
  const id = text(d.id);
  const variant = text(d.variant_id);
  const product = text(d.product_id);
  const qty = int(d.qty);
  const price = int(d.unit_price);
  const mods = int(d.modifiers_total);
  if (!id || !variant || !product || qty === null || qty < 1 || price === null || price < 0 || mods === null)
    return null;
  const modifiers: QrModifier[] = [];
  for (const m of Array.isArray(d.modifiers) ? d.modifiers : []) {
    const read = readModifier(m);
    if (!read) return null;
    modifiers.push(read);
  }
  return {
    id,
    variant_id: variant,
    product_id: product,
    product_name: typeof d.product_name === "string" ? d.product_name : "",
    variant_name: typeof d.variant_name === "string" ? d.variant_name : "",
    category_id: text(d.category_id),
    qty,
    unit_price: price,
    modifiers,
    modifiers_total: mods,
    tax_exempt: d.tax_exempt === true,
    ...(d.fee_flag === true ? { fee_flag: true } : {}),
    note: typeof d.note === "string" ? d.note : "",
  };
}

function readPay(d: unknown): QrPay | null {
  if (!isData(d)) return null;
  const bill = text(d.bill_id);
  const intent = text(d.intent_id);
  const method = text(d.method_code);
  const total = int(d.total);
  if (!bill || !intent || !method || total === null || total <= 0) return null;
  const pricing = readPricing(d.pricing);
  return { bill_id: bill, intent_id: intent, method_code: method, total, ...(pricing ? { pricing } : {}) };
}

/** The `fnb_qr_order` entity as a row; null when a line cannot be read (a half-read order is never shown). */
export function readQrOrder(id: string, d: unknown): QrOrderRow | null {
  if (!isData(d) || !Array.isArray(d.lines) || d.lines.length === 0) return null;
  const outlet = text(d.outlet_id);
  const table = text(d.table_id);
  const subtotal = int(d.subtotal);
  if (!outlet || subtotal === null) return null;
  // A `pay` that is present but broken is a broken row: accepting it as an ordinary order would lose the paid QRIS.
  const pay = d.pay === undefined || d.pay === null ? null : readPay(d.pay);
  if (d.pay !== undefined && d.pay !== null && !pay) return null;
  // `table_id` is null for a kiosk order; the key must still be there (a missing key is a broken row).
  if (!("table_id" in d)) return null;
  const lines: QrLine[] = [];
  for (const l of d.lines) {
    const read = readLine(l);
    if (!read) return null;
    lines.push(read);
  }
  return {
    id,
    outlet_id: outlet,
    table_id: table,
    table_name: typeof d.table_name === "string" ? d.table_name : "",
    customer_name: typeof d.customer_name === "string" ? d.customer_name : "",
    note: typeof d.note === "string" ? d.note : "",
    subtotal,
    created_at: text(d.created_at) ?? "",
    lines,
    pay,
    archived_at: null,
  };
}

/** "unknown": not an entity of this module, "bad": a malformed row (skipped), "ok": applied. */
export async function applyQrOrderChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: (table: string, row: Row) => void,
): Promise<"unknown" | "bad" | "ok"> {
  if (c.entity !== QR_ORDER_ENTITY) return "unknown";
  if (c.op === "archive") {
    // Decided (here or on another device): the order leaves the list.
    put(QR_ORDERS_TABLE, { ...((await store.get(QR_ORDERS_TABLE, id)) ?? { id }), id, archived_at: stamp });
    return "ok";
  }
  const row = readQrOrder(id, data);
  if (!row) return "bad";
  put(QR_ORDERS_TABLE, row);
  return "ok";
}
