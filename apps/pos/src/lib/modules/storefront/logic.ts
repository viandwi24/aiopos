// What the cashier does with an online shop order, as pure functions: which orders wait, the bill an order becomes and the
// mutations that go to the outbox with it. No storage, no screen.
import type { NewMutation, Row } from "@pos/sync";
import type { ExternalBill, ExternalLine } from "../../cashier/engine-bills";
import type { Prepaid } from "../../cashier/prepaid-hooks";
import type { PricingFee } from "../../cashier/types";
import { LINK_MUTATION, STOREFRONT_ORDERS_TABLE, type StorefrontLine, type StorefrontOrderRow } from "./rows";

/** Waiting orders of the device's outlet, oldest first. A paid order or one the owner confirmed stays until it has a bill. */
export function waiting(rows: ReadonlyArray<StorefrontOrderRow>, outletId?: string): StorefrontOrderRow[] {
  return rows
    .filter((r) => !r.archived_at)
    .filter((r) => !outletId || r.outlet_id === outletId)
    .sort((a, b) => a.created_at.localeCompare(b.created_at));
}

/** The label of the bill: the order code the buyer sees. */
export const billLabel = (o: StorefrontOrderRow): string => `Toko online ${o.code}`.trim();

/** One order line as a bill line: quantity in thousandths, the server's frozen unit price. */
export function toBillLine(l: StorefrontLine): ExternalLine {
  return {
    product_id: l.product_id,
    variant_id: l.variant_id,
    product_name: l.product_name,
    variant_name: l.variant_name,
    category_id: l.category_id,
    qty_milli: l.qty * 1000,
    unit_price: l.unit_price,
    tax_exempt: l.tax_exempt,
    ...(l.fee_flag ? { fee_flag: true } : {}),
    note: "",
    modifiers: [],
  };
}

/** The name of the shipping fee on the bill and the receipt. */
export const SHIPPING_FEE_NAME = "Ongkir";

/**
 * The shipping fee as a bill fee: fixed, order level, not taxable, for every order type, and added after rounding (the goods
 * are rounded by the business rule, the carrier's price is paid as it is), exactly as the server totalled the order. None when
 * nothing is shipped.
 */
export function shippingFees(o: StorefrontOrderRow): PricingFee[] {
  return o.shipping_fee > 0
    ? [{ name: SHIPPING_FEE_NAME, kind: "amount", value: o.shipping_fee, after_rounding: true }]
    : [];
}

/** The local row of an order that has its bill: it leaves the list at once, the server's archive confirms it. */
export function linkedRow(o: StorefrontOrderRow, now: Date): { table: string; row: Row } {
  return { table: STOREFRONT_ORDERS_TABLE, row: { ...o, archived_at: now.toISOString() } };
}

/**
 * "Buat tagihan": the order becomes an open bill under the id the server fixed (the QRIS intent of a paid order names it),
 * and in the same local transaction the link goes to the outbox, after `order.save_open`.
 */
export function acceptBill(o: StorefrontOrderRow, now: Date): ExternalBill {
  return {
    orderId: o.bill_id,
    label: billLabel(o),
    orderType: "takeaway",
    lines: o.lines.map(toBillLine),
    // The rates of the moment the order was placed, when the server kept them: the bill total is then the order total.
    ...(o.pricing ? { pricing: o.pricing } : {}),
    extraFees: shippingFees(o),
    extra: (orderId, actorId): { puts: { table: string; row: Row }[]; mutations: NewMutation[] } => ({
      puts: [linkedRow(o, now)],
      mutations: [
        {
          type: LINK_MUTATION,
          actor_id: actorId,
          payload: { storefront_order_id: o.id, order_id: orderId },
        },
      ],
    }),
  };
}

/** The paid QRIS of the order whose bill is `billId`, or null (the till takes it at "Bayar"). */
export function prepaidOf(rows: ReadonlyArray<StorefrontOrderRow>, billId: string): Prepaid | null {
  const o = rows.find((r) => r.bill_id === billId && r.intent_id && r.payment_status === "paid");
  return o?.intent_id
    ? { intent_id: o.intent_id, amount: o.total, method_code: o.intent_method || "qris" }
    : null;
}
