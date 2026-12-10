// The local copy of the sync entity `storefront_order` of the module sales.storefront
// (docs/specs/modules/sales-storefront.md): online shop orders the owner confirmed, waiting for the cashier to make a bill.
// Pure: no storage, no screen. The buyer's name, phone and address never come to a device, so they are not here.
import type { Change, LocalStore, Row } from "@pos/sync";
import { readPricing } from "../../cashier/pricing";
import type { Pricing } from "../../cashier/types";

export const STOREFRONT_KEY = "sales.storefront";
export const STOREFRONT_ORDERS_TABLE = "storefront_orders";
export const STOREFRONT_TABLES = [STOREFRONT_ORDERS_TABLE];
/** Sync entity name and mutation type (offline-sync.md). */
export const STOREFRONT_ENTITY = "storefront_order";
export const LINK_MUTATION = "storefront.order.link" as const;

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);

export interface StorefrontLine {
  id: string;
  variant_id: string;
  product_id: string;
  product_name: string;
  variant_name: string;
  category_id: string | null;
  qty: number;
  unit_price: number;
  tax_exempt: boolean;
  /** The product's fee flag (server-read): flagged fees apply to this line. */
  fee_flag?: boolean;
}

export interface StorefrontOrderRow extends Row {
  outlet_id: string;
  code: string;
  fulfillment: string;
  pay_method: string;
  payment_status: string;
  goods_total: number;
  /** Shipping fee in rupiah (0 for pickup) and the whole total the buyer pays, goods plus shipping. */
  shipping_fee: number;
  total: number;
  /** The bill id the server fixed: the QRIS intent of a paid order was made for it. */
  bill_id: string;
  /** Set for an order paid by QRIS: the intent and its method code. */
  intent_id: string | null;
  intent_method: string;
  created_at: string;
  lines: StorefrontLine[];
  /**
   * The copy of the business rates the goods total was quoted with (taxes, fees, rounding rule): the till prices the bill
   * with it, not with its settings now. Absent on orders made before the server kept it.
   */
  pricing?: Pricing;
  archived_at: string | null;
}

function readLine(d: unknown): StorefrontLine | null {
  if (!isData(d)) return null;
  const id = text(d.id);
  const variant = text(d.variant_id);
  const product = text(d.product_id);
  const qty = int(d.qty);
  const price = int(d.unit_price);
  if (!id || !variant || !product || qty === null || qty < 1 || price === null || price < 0) return null;
  return {
    id,
    variant_id: variant,
    product_id: product,
    product_name: typeof d.product_name === "string" ? d.product_name : "",
    variant_name: typeof d.variant_name === "string" ? d.variant_name : "",
    category_id: text(d.category_id),
    qty,
    unit_price: price,
    tax_exempt: d.tax_exempt === true,
    ...(d.fee_flag === true ? { fee_flag: true } : {}),
  };
}

/** The `storefront_order` entity as a row; null when a field cannot be read (a half-read order is never shown). */
export function readStorefrontOrder(id: string, d: unknown): StorefrontOrderRow | null {
  if (!isData(d) || !Array.isArray(d.lines) || d.lines.length === 0) return null;
  const outlet = text(d.outlet_id);
  const bill = text(d.bill_id);
  const goods = int(d.goods_total);
  const shipping = d.shipping_fee === undefined ? 0 : int(d.shipping_fee);
  if (!outlet || !bill || goods === null || shipping === null || shipping < 0) return null;
  const total = d.total === undefined ? goods + shipping : int(d.total);
  if (total === null || total !== goods + shipping) return null;
  const lines: StorefrontLine[] = [];
  for (const l of d.lines) {
    const read = readLine(l);
    if (!read) return null;
    lines.push(read);
  }
  const pricing = readPricing(d.pricing);
  return {
    id,
    outlet_id: outlet,
    code: typeof d.code === "string" ? d.code : "",
    fulfillment: typeof d.fulfillment === "string" ? d.fulfillment : "",
    pay_method: typeof d.pay_method === "string" ? d.pay_method : "",
    payment_status: typeof d.payment_status === "string" ? d.payment_status : "",
    goods_total: goods,
    shipping_fee: shipping,
    total,
    bill_id: bill,
    intent_id: text(d.intent_id),
    intent_method: typeof d.intent_method === "string" ? d.intent_method : "",
    created_at: text(d.created_at) ?? "",
    lines,
    ...(pricing ? { pricing } : {}),
    archived_at: null,
  };
}

/** "unknown": not an entity of this module, "bad": a malformed row (skipped), "ok": applied. */
export async function applyStorefrontChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: (table: string, row: Row) => void,
): Promise<"unknown" | "bad" | "ok"> {
  if (c.entity !== STOREFRONT_ENTITY) return "unknown";
  if (c.op === "archive") {
    // Linked to a bill, cancelled or finished: it leaves the list.
    put(STOREFRONT_ORDERS_TABLE, {
      ...((await store.get(STOREFRONT_ORDERS_TABLE, id)) ?? { id }),
      id,
      archived_at: stamp,
    });
    return "ok";
  }
  const row = readStorefrontOrder(id, data);
  if (!row) return "bad";
  put(STOREFRONT_ORDERS_TABLE, row);
  return "ok";
}
