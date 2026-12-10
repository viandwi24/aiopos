// What the cashier does with a QR order, as pure functions: which orders are still worth showing, the bill lines an
// accepted order becomes, and the mutations that go to the outbox with them. No storage, no screen.
import type { NewMutation, Row } from "@pos/sync";
import type { ExternalBill, ExternalLine } from "../../cashier/engine-bills";
import type { Prepaid } from "../../cashier/prepaid-hooks";
import { QR_ORDERS_TABLE, type QrLine, type QrOrderRow, RESOLVE_MUTATION } from "./rows";

/** A request older than this is hidden (spec: the guest has long left; the server keeps it until it is decided). */
export const STALE_MS = 2 * 60 * 60 * 1000;
/** The longest reason the server accepts. */
export const MAX_REASON = 200;

/** Waiting orders of the device's outlet, oldest first, without those too old to answer. */
export function waiting(rows: ReadonlyArray<QrOrderRow>, now: Date, outletId?: string): QrOrderRow[] {
  return rows
    .filter((r) => !r.archived_at)
    .filter((r) => !outletId || r.outlet_id === outletId)
    .filter((r) => {
      const t = Date.parse(r.created_at);
      return Number.isNaN(t) || now.getTime() - t <= STALE_MS;
    })
    .sort((a, b) => a.created_at.localeCompare(b.created_at));
}

/** The label of the bill: the table, and the guest's name when there is one. */
export function billLabel(o: QrOrderRow): string {
  const table = o.table_name.trim() || "QR";
  const who = o.customer_name.trim();
  return who ? `${table} · ${who}` : table;
}

/** One order line as a bill line: quantity in thousandths, the server's frozen unit price and options. */
export function toBillLine(l: QrLine): ExternalLine {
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
    note: l.note,
    modifiers: l.modifiers.map((m) => ({ ...m })),
  };
}

/** The local row of an order that was decided: it leaves the list at once, the server's archive confirms it. */
export function decidedRow(o: QrOrderRow, now: Date): { table: string; row: Row } {
  return { table: QR_ORDERS_TABLE, row: { ...o, archived_at: now.toISOString() } };
}

/**
 * Accepting: the order becomes an open bill (`order.save_open`, written by the engine) and, in the same local
 * transaction, the table is attached and the order is marked accepted with the bill's id. The order of the three
 * mutations is the one the server needs: the bill first, then the table, then the decision that points to the bill.
 */
export function acceptBill(o: QrOrderRow, now: Date): ExternalBill {
  return {
    // A paid order becomes the bill the server named: the QRIS intent was made for that order id.
    ...(o.pay ? { orderId: o.pay.bill_id } : {}),
    label: billLabel(o),
    // A paid order is priced with the rates its total was quoted with (PAR-16, repairs PAR-11).
    ...(o.pay?.pricing ? { pricing: o.pay.pricing } : {}),
    // A kiosk order has no table: it is a counter order (docs/specs/device-roles.md).
    orderType: o.table_id ? "dine_in" : "takeaway",
    lines: o.lines.map(toBillLine),
    extra: (orderId, actorId): { puts: { table: string; row: Row }[]; mutations: NewMutation[] } => ({
      puts: [decidedRow(o, now)],
      mutations: [
        // No table, no `fnb.tables.set` (a kiosk order).
        ...(o.table_id
          ? [
              {
                type: "fnb.tables.set" as const,
                actor_id: actorId,
                payload: { order_id: orderId, table_ids: [o.table_id] },
              },
            ]
          : []),
        {
          type: RESOLVE_MUTATION,
          actor_id: actorId,
          payload: { qr_order_id: o.id, decision: "accept", order_id: orderId },
        },
      ],
    }),
  };
}

/** The paid QRIS of the order whose bill is `billId` (saved from a QR order paid on the guest's phone), or null. */
export function prepaidOf(rows: ReadonlyArray<QrOrderRow>, billId: string): Prepaid | null {
  const o = rows.find((r) => r.pay?.bill_id === billId);
  return o?.pay ? { intent_id: o.pay.intent_id, amount: o.pay.total, method_code: o.pay.method_code } : null;
}

/** Rejecting: one mutation, with an optional reason the guest sees. */
export function rejectMutation(o: QrOrderRow, actorId: string, reason: string): NewMutation {
  const why = [...reason.trim()].slice(0, MAX_REASON).join("");
  return {
    type: RESOLVE_MUTATION,
    actor_id: actorId,
    payload: { qr_order_id: o.id, decision: "reject", ...(why ? { reason: why } : {}) },
  };
}
