// A cart as rows of the local `orders` and `order_lines` tables (schema.sql), and back.
// The order row has status `draft`: it exists only on this device until payment turns it into
// `order.complete` (CORE-12). No mutation is queued for a cart, so the server never sees half a sale.

import type { Row } from "@pos/sync";
import { totals } from "./cart";
import { modifiersTotal } from "./modifiers";
import { chargeFields, readCharges } from "./pricing";
import type { Cart, CartCustomer, CartDiscount, CartLine, LineModifier, OrderType } from "./types";

export const DRAFT = "draft";

const ORDER_TYPES: ReadonlyArray<string> = ["dine_in", "takeaway", "delivery"];

export function cartToRows(cart: Cart): { order: Row; lines: Row[] } {
  const t = totals(cart);
  const p = cart.pricing;
  const order: Row = {
    id: cart.id,
    business_id: cart.identity.business_id,
    outlet_id: cart.identity.outlet_id,
    device_id: cart.identity.device_id,
    number: cart.number,
    channel: "pos",
    order_type: cart.order_type,
    status: DRAFT,
    tax_rate_bp: p.tax_rate_bp,
    tax_inclusive: p.tax_inclusive,
    tax_includes_service: p.tax_includes_service,
    service_charge_bp: p.service_charge_bp,
    rounding_mode: p.rounding_mode,
    rounding_unit: p.rounding_unit,
    subtotal: t.subtotal,
    discount_total: t.discount_total,
    service_charge_total: t.service_charge_total,
    tax_total: t.tax_total,
    fee_total: t.fee_total ?? 0,
    rounding: t.rounding,
    total: t.total,
    paid_total: 0,
    // CORE-30: the customer of the sale; sent as `order.customer_id`.
    customer_id: cart.customer?.id ?? null,
    created_by: cart.created_by,
    created_at: cart.created_at,
    // Local only: reading the lines back needs no scan, and their order is kept.
    line_ids: cart.lines.map((l) => l.id),
    ext: {
      service_order_types: p.service_order_types,
      // PAR-16: several taxes and extra fees the order is priced with; absent for one tax and no fee.
      ...chargeFields(p),
      outlet_code: cart.identity.outlet_code,
      device_code: cart.identity.device_code,
      // Local only until payment: the order discount (CORE-12) with its approval, if any.
      discount: cart.discount ?? null,
      // Local only: name and phone as chosen, for the cart, the receipt and the WhatsApp share.
      customer: cart.customer ?? null,
    },
  };
  const lines: Row[] = cart.lines.map((l) => ({
    id: l.id,
    business_id: cart.identity.business_id,
    order_id: cart.id,
    product_id: l.product_id,
    variant_id: l.variant_id,
    product_name: l.product_name,
    variant_name: l.variant_name,
    category_id: l.category_id,
    qty: l.qty_milli / 1000,
    qty_milli: l.qty_milli,
    unit_price: l.unit_price,
    tax_exempt: l.tax_exempt,
    fee_flag: l.fee_flag === true,
    note: l.note,
    modifiers: l.modifiers ?? [],
    modifiers_total: modifiersTotal(l.modifiers),
    // Local only until payment; the payload carries it as a `discounts` row.
    discount: l.discount ?? null,
    // `removed` is local; the schema's `voided` needs a reason and an approver, a cart line needs neither.
    status: l.status,
    created_by: cart.created_by,
    created_at: l.created_at,
  }));
  return { order, lines };
}

const str = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);
const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v);

/** Stored options of a line; a broken item is dropped rather than priced wrong (it never reaches the cart). */
export function readModifiers(v: unknown): LineModifier[] {
  if (!Array.isArray(v)) return [];
  return v.flatMap((m) => {
    if (!isObj(m)) return [];
    const delta = int(m.price_delta);
    const gid = str(m.group_id);
    const mid = str(m.modifier_id);
    const name = str(m.name);
    if (!gid || !mid || !name || delta === null || delta < 0) return [];
    return [
      {
        group_id: gid,
        group_name: typeof m.group_name === "string" ? m.group_name : "",
        modifier_id: mid,
        name,
        price_delta: delta,
      },
    ];
  });
}

/** A stored discount, or null when it is missing or not readable. */
export function readDiscount(v: unknown): CartDiscount | null {
  if (!isObj(v)) return null;
  const id = str(v.id);
  const value = int(v.value);
  const by = str(v.created_by);
  const at = str(v.created_at);
  if (!id || value === null || value < 1 || !by || !at) return null;
  if (v.kind !== "percent" && v.kind !== "amount") return null;
  const a = isObj(v.approval) ? v.approval : null;
  const approval =
    a && str(a.permission) && str(a.approver_id) && str(a.approved_at)
      ? {
          ...(str(a.id) ? { id: str(a.id) as string } : {}),
          permission: a.permission as string,
          approver_id: a.approver_id as string,
          approved_at: a.approved_at as string,
          target_id: str(a.target_id),
        }
      : null;
  return {
    id,
    kind: v.kind,
    value,
    reason: typeof v.reason === "string" ? v.reason : "",
    created_by: by,
    created_at: at,
    approval,
    ...(int(v.approved_bp) !== null ? { approved_bp: int(v.approved_bp) as number } : {}),
    ...(typeof v.approver_name === "string" ? { approver_name: v.approver_name } : {}),
    ...(v.module === true ? { module: true as const } : {}),
  };
}

/** A stored cart customer, or null. */
export function readCartCustomer(v: unknown): CartCustomer | null {
  if (!isObj(v)) return null;
  const id = str(v.id);
  const name = str(v.name);
  return id && name ? { id, name, phone: str(v.phone) } : null;
}

/** The cart in a stored order, or null when the row is not a readable draft (never throws). */
export function rowsToCart(order: Row, lineRows: ReadonlyArray<Row | undefined>): Cart | null {
  if (order.status !== DRAFT) return null;
  const ext = (order.ext ?? {}) as Record<string, unknown>;
  const business = str(order.business_id);
  const outlet = str(order.outlet_id);
  const device = str(order.device_id);
  const number = str(order.number);
  const createdBy = str(order.created_by);
  const createdAt = str(order.created_at);
  const taxRate = int(order.tax_rate_bp);
  const service = int(order.service_charge_bp);
  const unit = int(order.rounding_unit);
  const outletCode = str(ext.outlet_code);
  const deviceCode = str(ext.device_code);
  if (!business || !outlet || !device || !number || !createdBy || !createdAt) return null;
  if (taxRate === null || service === null || unit === null || !outletCode || !deviceCode) return null;
  const mode = order.rounding_mode;
  if (mode !== "none" && mode !== "down" && mode !== "up" && mode !== "nearest") return null;

  const lines: CartLine[] = [];
  for (const r of lineRows) {
    if (!r) continue;
    const qty = int(r.qty_milli);
    const price = int(r.unit_price);
    const id = str(r.id);
    const product = str(r.product_id);
    const variant = str(r.variant_id);
    const name = str(r.product_name);
    const at = str(r.created_at);
    if (!id || !product || !variant || !name || !at || qty === null || price === null) continue;
    lines.push({
      id,
      product_id: product,
      variant_id: variant,
      product_name: name,
      variant_name: typeof r.variant_name === "string" ? r.variant_name : "",
      category_id: str(r.category_id),
      qty_milli: qty,
      unit_price: price,
      tax_exempt: r.tax_exempt === true,
      ...(r.fee_flag === true ? { fee_flag: true } : {}),
      note: typeof r.note === "string" ? r.note : "",
      status: r.status === "removed" ? "removed" : "active",
      created_at: at,
      ...(Array.isArray(r.modifiers) && r.modifiers.length > 0
        ? { modifiers: readModifiers(r.modifiers) }
        : {}),
      ...(readDiscount(r.discount) ? { discount: readDiscount(r.discount) } : {}),
    });
  }

  const serviceTypes = Array.isArray(ext.service_order_types)
    ? (ext.service_order_types.filter((x) => typeof x === "string" && ORDER_TYPES.includes(x)) as OrderType[])
    : [];
  return {
    id: String(order.id),
    number,
    identity: {
      business_id: business,
      outlet_id: outlet,
      device_id: device,
      outlet_code: outletCode,
      device_code: deviceCode,
    },
    created_by: createdBy,
    created_at: createdAt,
    order_type:
      typeof order.order_type === "string" && ORDER_TYPES.includes(order.order_type)
        ? (order.order_type as OrderType)
        : null,
    ...(readDiscount(ext.discount) ? { discount: readDiscount(ext.discount) } : {}),
    ...(readCartCustomer(ext.customer) ? { customer: readCartCustomer(ext.customer) } : {}),
    pricing: {
      tax_rate_bp: taxRate,
      tax_inclusive: order.tax_inclusive === true,
      tax_includes_service: order.tax_includes_service === true,
      service_charge_bp: service,
      service_order_types: serviceTypes,
      rounding_mode: mode,
      rounding_unit: unit,
      ...readCharges(ext),
    },
    lines,
  };
}
