// Transaction history on this device (CORE-34, US-102): the paid orders kept in the local store, searchable
// offline, with their lines, options, discounts and payments, and the receipt to reprint as "SALINAN". The server
// does not send orders to devices yet, so a tablet sees only what it sold itself (docs/specs/sales.md CORE-34).
// Pure: rows in, entries out. Amounts are the ones stored when the order was paid, never recomputed here.

import { computeOrder, receiptUrl } from "@pos/contracts";
import { displayReceiptNo, type ReceiptData, receiptSequence } from "@pos/ui/print";
import { modifiersTotal, modifierText } from "./modifiers";
import { formatIssuedAt, kasbonNotes, receiptHeader, receiptQr } from "./print/receipt";
import { orderCharges } from "./refund";
import { readDiscount, readModifiers } from "./rows";
import type { CartDiscount, CashierSettings, LineModifier, OrderType, SalePayment } from "./types";

type Row = { id: string; [k: string]: unknown };

export interface HistoryLine {
  id: string;
  name: string;
  qty_milli: number;
  unit_price: number;
  modifiers: LineModifier[];
  note: string;
  discount: CartDiscount | null;
}

export interface HistoryEntry {
  id: string;
  number: string;
  order_type: OrderType | null;
  shift_id: string | null;
  created_by: string;
  closed_at: string;
  subtotal: number;
  discount_total: number;
  service_charge_total: number;
  tax_total: number;
  rounding: number;
  total: number;
  tax_inclusive: boolean;
  /** Named tax and fee rows when the order had several taxes or extra fees (PAR-16); absent otherwise. */
  taxes?: { label: string; amount: number }[];
  fees?: { label: string; amount: number }[];
  lines: HistoryLine[];
  discount: CartDiscount | null;
  payments: SalePayment[];
  /** `paid`, or after a refund on this device `partially_refunded` / `refunded` (CORE-24). */
  status: string;
  /** CORE-30: the customer's name as chosen at the sale; empty without one. */
  customer_name: string;
  /** Digital receipt token (CORE-22), when the sale made one. */
  receipt_token: string | null;
  /** Names by membership id (seller, approvers), from the staff rows on this device. */
  names: Readonly<Record<string, string>>;
}

const num = (v: unknown): number => (typeof v === "number" && Number.isSafeInteger(v) ? v : 0);
const str = (v: unknown): string => (typeof v === "string" ? v : "");

function readPayments(order: Row, paymentRows: ReadonlyArray<Row>): SalePayment[] {
  // The order keeps the payments as they were shown (with method names); older rows only have payment rows.
  if (Array.isArray(order.payments)) {
    return (order.payments as unknown[]).flatMap((p) => {
      if (typeof p !== "object" || p === null) return [];
      const x = p as Record<string, unknown>;
      return [
        {
          id: str(x.id),
          method_code: str(x.method_code),
          method_name: str(x.method_name) || str(x.method_code),
          kind: x.kind === "cash" || x.kind === "receivable" ? x.kind : "manual",
          amount: num(x.amount),
          ...(typeof x.due_date === "string" ? { due_date: x.due_date } : {}),
          ...(typeof x.tendered === "number"
            ? { tendered: num(x.tendered), change_due: num(x.change_due) }
            : {}),
          ...(typeof x.reference === "string" ? { reference: x.reference } : {}),
        } satisfies SalePayment,
      ];
    });
  }
  return paymentRows.map((p) => ({
    id: p.id,
    method_code: str(p.method_code),
    method_name: p.method_code === "cash" ? "Tunai" : str(p.method_code),
    kind: p.method_code === "cash" ? "cash" : "manual",
    amount: num(p.amount),
    ...(typeof p.tendered === "number" ? { tendered: num(p.tendered), change_due: num(p.change_due) } : {}),
    ...(typeof p.reference === "string" ? { reference: p.reference } : {}),
  }));
}

export function toHistoryEntry(
  order: Row,
  lineRows: ReadonlyArray<Row>,
  paymentRows: ReadonlyArray<Row>,
  names: Readonly<Record<string, string>> = {},
): HistoryEntry {
  const ext = (typeof order.ext === "object" && order.ext !== null ? order.ext : {}) as Record<
    string,
    unknown
  >;
  const type = order.order_type;
  return {
    id: order.id,
    number: str(order.number),
    order_type: type === "dine_in" || type === "takeaway" || type === "delivery" ? type : null,
    shift_id: typeof order.shift_id === "string" ? order.shift_id : null,
    created_by: str(order.created_by),
    closed_at: str(order.closed_at) || str(order.created_at),
    subtotal: num(order.subtotal),
    discount_total: num(order.discount_total),
    service_charge_total: num(order.service_charge_total),
    tax_total: num(order.tax_total),
    rounding: num(order.rounding),
    total: num(order.total),
    tax_inclusive: order.tax_inclusive === true,
    ...orderCharges(order, lineRows, false),
    lines: lineRows
      .filter((l) => l.status !== "removed")
      .map((l) => ({
        id: l.id,
        name: l.variant_name ? `${str(l.product_name)} ${str(l.variant_name)}` : str(l.product_name),
        qty_milli: num(l.qty_milli),
        unit_price: num(l.unit_price),
        modifiers: readModifiers(l.modifiers),
        note: str(l.note),
        discount: readDiscount(l.discount),
      })),
    discount: readDiscount(ext.discount),
    payments: readPayments(order, paymentRows),
    status: str(order.status) || "paid",
    customer_name: str((ext.customer as Record<string, unknown> | null)?.name),
    receipt_token: str(order.receipt_token) || null,
    names,
  };
}

/** Digits only: "47.500", "Rp47.500" and "47500" all find a total of 47.500. */
const digits = (s: string): string => s.replace(/\D/g, "");

/** Search by receipt number or customer name (any part, no case) or by amount (the exact total). Empty: everything. */
export function searchHistory(entries: ReadonlyArray<HistoryEntry>, query: string): HistoryEntry[] {
  const q = query.trim().toLowerCase();
  if (q === "") return [...entries];
  const amount = /^(rp)?\s*[\d.]+$/.test(q) ? digits(q) : "";
  return entries.filter(
    (e) =>
      e.number.toLowerCase().includes(q) ||
      (e.customer_name !== "" && e.customer_name.toLowerCase().includes(q)) ||
      (amount !== "" && String(e.total) === amount),
  );
}

/** Orders of one shift, or of one local day (`YYYY-MM-DD` in the business time zone). */
export function filterHistory(
  entries: ReadonlyArray<HistoryEntry>,
  scope: { shiftId: string } | { day: string; timeZone: string } | "all",
): HistoryEntry[] {
  if (scope === "all") return [...entries];
  if ("shiftId" in scope) return entries.filter((e) => e.shift_id === scope.shiftId);
  return entries.filter(
    (e) => e.closed_at && formatIssuedAt(e.closed_at, scope.timeZone).slice(0, 10) === scope.day,
  );
}

/**
 * The receipt of a stored order for a reprint (CORE-34 rule 3). Line totals are (price + options) x quantity as
 * stored; the order totals are the stored ones. The print layer adds "SALINAN" (`copy: true`).
 */
export function historyReceipt(
  entry: HistoryEntry,
  settings: CashierSettings,
  outletCode: string,
  /** Origin of the web app, for the QR of the digital receipt. */
  webBase?: string,
): ReceiptData {
  const cash = entry.payments.filter((p) => p.kind === "cash");
  const change = cash.reduce((s, p) => s + (p.change_due ?? 0), 0);
  const notes = kasbonNotes(entry.payments);
  const qrUrl = receiptQr(
    settings,
    webBase && entry.receipt_token ? receiptUrl(webBase, entry.receipt_token) : undefined,
  );
  // The advanced options (PAR-19) that need nothing but the stored order. The customer address, the points and the
  // tax percent are not stored with the order on the device, so a reprint leaves them out.
  const adv = settings.receipt ?? {};
  const sequence = adv.show_sequence === true ? receiptSequence(entry.number) : "";
  const signature = adv.show_debt_signature === true && entry.payments.some((p) => p.kind === "receivable");
  return {
    ...receiptHeader(settings, outletCode, entry.names[entry.created_by] ?? ""),
    receiptNo: displayReceiptNo(entry.number, adv.number_prefix),
    ...(sequence ? { sequence } : {}),
    ...(adv.show_total_qty === true
      ? { totalQty: entry.lines.reduce((n, l) => n + l.qty_milli, 0) / 1000 }
      : {}),
    issuedAt: formatIssuedAt(entry.closed_at, settings.timezone),
    ...(entry.customer_name ? { customer: entry.customer_name } : {}),
    lines: entry.lines.map((l) => {
      const opts = [modifierText(l.modifiers), l.note].filter((x) => x !== "");
      return {
        name: l.name,
        qty: l.qty_milli / 1000,
        unitPrice: l.unit_price + modifiersTotal(l.modifiers),
        total: lineGrossOf(l),
        ...(opts.length > 0 ? { options: opts } : {}),
      };
    }),
    subtotal: entry.subtotal,
    discount: entry.discount_total || undefined,
    serviceFee: entry.service_charge_total || undefined,
    tax: entry.tax_total || undefined,
    ...(entry.taxes ? { taxes: entry.taxes } : {}),
    ...(entry.fees ? { fees: entry.fees } : {}),
    rounding: entry.rounding || undefined,
    total: entry.total,
    payments: entry.payments.map((p) => ({ method: p.method_name, amount: p.tendered ?? p.amount })),
    change: change || undefined,
    ...(notes.length > 0 ? { notes } : {}),
    ...(signature ? { signature: true } : {}),
    ...(qrUrl ? { qrUrl } : {}),
  };
}

/**
 * The line gross as computeOrder made it when the order was paid. Recomputed with the same function (not added
 * up here), so the reprint and the original agree.
 */
export function lineGrossOf(l: Pick<HistoryLine, "unit_price" | "qty_milli" | "modifiers">): number {
  return computeOrder({
    lines: [
      { unit_price: l.unit_price, modifiers_total: modifiersTotal(l.modifiers), qty_milli: l.qty_milli },
    ],
  }).subtotal;
}
