// Slips that are not the receipt of a sale: a part payment of an open bill (CORE-15) and a kasbon repayment
// (CORE-20, "Pelunasan sebagian tercetak di struk dengan sisa kasbon"). Pure: data in, `ReceiptData` out; the paper
// layout is @pos/ui/print. Amounts come from the engine (settlePayments, planRepayment), never added up here
// beyond what is already settled.

import { idr, type ReceiptData } from "@pos/ui/print";
import { activeLines, totals } from "../cart";
import type { Repayment } from "../customers";
import { modifiersTotal, modifierText } from "../modifiers";
import type { Cart, CashierSettings } from "../types";
import { formatIssuedAt, receiptHeader } from "./receipt";

export interface PartPaid {
  id: string;
  method_name: string;
  amount: number;
  /** Cash handed over; equals `amount` for other methods. */
  tendered: number;
  paid_at: string;
}

/** The slip of one part payment: the bill as it stands, this payment, what is paid so far and what is left. */
export function partReceipt(
  cart: Cart,
  paid: PartPaid,
  settings: CashierSettings,
  cashierName: string,
  /** Paid on the bill before this payment. */
  before: number,
): ReceiptData {
  const t = totals(cart);
  const after = before + paid.amount;
  return {
    ...receiptHeader(settings, cart.identity.outlet_code, cashierName),
    receiptNo: cart.number,
    issuedAt: formatIssuedAt(paid.paid_at, settings.timezone),
    ...(cart.customer ? { customer: cart.customer.name } : {}),
    banner: "PEMBAYARAN SEBAGIAN",
    lines: activeLines(cart).map((l, i) => {
      const options = [modifierText(l.modifiers), l.note].filter((x) => x !== "");
      return {
        name: l.variant_name ? `${l.product_name} ${l.variant_name}` : l.product_name,
        qty: l.qty_milli / 1000,
        unitPrice: l.unit_price + modifiersTotal(l.modifiers),
        total: t.lines[i].gross,
        ...(options.length > 0 ? { options } : {}),
      };
    }),
    subtotal: t.subtotal,
    discount: t.discount_total || undefined,
    serviceFee: t.service_charge_total || undefined,
    tax: t.tax_total || undefined,
    rounding: t.rounding || undefined,
    total: t.total,
    payments: [{ method: paid.method_name, amount: paid.tendered }],
    change: paid.tendered - paid.amount || undefined,
    notes: [
      { label: "Sudah dibayar", value: idr(after) },
      { label: "Sisa tagihan", value: idr(Math.max(t.total - after, 0)) },
    ],
  };
}

/** Number on a repayment slip: `PL-` and the end of the first payment id (a repayment has no receipt number). */
export function repaymentNumber(r: Repayment): string {
  const id = r.payload.payments[0]?.id ?? "";
  return `PL-${id.replace(/-/g, "").slice(-8).toUpperCase()}`;
}

/** The slip of a kasbon repayment: each kasbon repaid, the money, and the kasbon left. */
export function repaymentReceipt(
  r: Repayment,
  input: { customerName: string; method_name: string; tendered: number; at: string },
  settings: CashierSettings,
  outletCode: string,
  cashierName: string,
): ReceiptData {
  const total = r.parts.reduce((s, p) => s + p.amount, 0);
  return {
    ...receiptHeader(settings, outletCode, cashierName),
    receiptNo: repaymentNumber(r),
    issuedAt: formatIssuedAt(input.at, settings.timezone),
    customer: input.customerName,
    banner: "PELUNASAN KASBON",
    lines: r.parts.map((p) => ({
      name: `Kasbon ${p.kasbon.order_number}`,
      qty: 1,
      unitPrice: p.amount,
      total: p.amount,
      options: [p.left > 0 ? `Sisa ${idr(p.left)}` : "Lunas"],
    })),
    subtotal: total,
    total,
    payments: [{ method: input.method_name, amount: input.tendered }],
    change: r.change || undefined,
    notes: [{ label: "Sisa kasbon", value: idr(r.outstandingAfter) }],
  };
}
