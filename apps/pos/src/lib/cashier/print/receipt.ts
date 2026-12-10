// What goes on the receipt of a paid cash order. Pure: the paper layout and the bytes belong to @pos/ui/print,
// the numbers come from `computeOrder` through `totals` (never added up here, hard rule 2).

import {
  displayReceiptNo,
  type PaperWidth,
  type ReceiptData,
  type ReceiptNote,
  receiptSequence,
  taxPercentText,
} from "@pos/ui/print";
import { activeLines, totals } from "../cart";
import { modifiersTotal, modifierText } from "../modifiers";
import { chargeRows } from "../pricing";
import type { Cart, CashierSettings, Sale, SalePayment } from "../types";
import { receiptExtraLines, receiptLineDetails } from "./receipt-lines";

export interface SaleForPrint {
  cart: Cart;
  sale: Sale;
  settings: CashierSettings;
  cashierName: string;
  /** The digital receipt link (CORE-22), printed as a QR when the business switched `receipt_show_qr` on. */
  receiptUrl?: string;
  /** The business logo as a 1-bit bitmap (PAR-01); printed when `show_logo` is not off. Missing: no logo. */
  logo?: ReceiptData["logo"];
}

/**
 * The parts every receipt and slip shares, after the receipt settings (CORE-21 rule 3): address and cashier only
 * when shown (default shown), the footer. "Logo" is the business name until logo upload exists (docs/PROJECT.md).
 */
export function receiptHeader(
  settings: CashierSettings,
  outletCode: string,
  cashier: string,
): Pick<ReceiptData, "businessName" | "outletName" | "address" | "cashier" | "footer"> {
  const r = settings.receipt ?? {};
  return {
    businessName: r.business_name || outletCode,
    outletName: r.outlet_name || undefined,
    address: r.show_address === false ? undefined : r.address || undefined,
    cashier: r.show_cashier === false ? undefined : cashier || undefined,
    footer: r.footer || undefined,
  };
}

/** The link as a QR only when the setting is on and there is a link. */
export function receiptQr(settings: CashierSettings, url: string | undefined): string | undefined {
  return settings.receipt?.show_qr === true && url ? url : undefined;
}

/** CORE-20 / flows F7 step 3: the receipt of a kasbon sale says when it is due. */
export function kasbonNotes(payments: ReadonlyArray<SalePayment> | undefined): ReceiptNote[] {
  return (payments ?? [])
    .filter((p) => p.kind === "receivable" && p.due_date)
    .map((p) => ({ label: "Jatuh tempo", value: p.due_date as string }));
}

/** `2026-12-06 10:05` in the business time zone (the generator takes dates as finished text). */
export function formatIssuedAt(iso: string, timeZone: string): string {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  }).formatToParts(new Date(iso));
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? "";
  return `${get("year")}-${get("month")}-${get("day")} ${get("hour")}:${get("minute")}`;
}

/**
 * The advanced options of the receipt (PAR-19), all off unless the owner turned them on in the "Lanjutan" panel.
 * `kasbon` says the sale has a receivable payment (the signature box is for that). `tax_rate_bp` is the rate copied
 * onto the order. Pure: the rows come from what is already on the cart and sale.
 */
export function advancedParts(
  settings: CashierSettings,
  cart: Cart,
  sale: Sale,
): Partial<
  Pick<ReceiptData, "sequence" | "customerAddress" | "totalQty" | "taxPercent" | "signature" | "notes">
> {
  const r = settings.receipt ?? {};
  const out: ReturnType<typeof advancedParts> = {};
  if (r.show_sequence === true) {
    const seq = receiptSequence(sale.number);
    if (seq) out.sequence = seq;
  }
  const address = sale.customer?.address ?? cart.customer?.address;
  if (r.show_customer_address === true && address) out.customerAddress = address;
  if (r.show_total_qty === true) {
    const milli = activeLines(cart).reduce((n, l) => n + l.qty_milli, 0);
    out.totalQty = milli / 1000;
  }
  if (r.hide_tax_percent !== true && cart.pricing.tax_rate_bp > 0) {
    out.taxPercent = taxPercentText(cart.pricing.tax_rate_bp);
  }
  if (r.show_debt_signature === true && (sale.payments ?? []).some((p) => p.kind === "receivable")) {
    out.signature = true;
  }
  if (r.show_points === true) {
    const rows = receiptExtraLines(cart);
    if (rows.length > 0) out.notes = rows;
  }
  return out;
}

export function paperOf(settings: CashierSettings): PaperWidth {
  return settings.receipt?.paper === 80 ? 80 : 58;
}

export function autoPrint(settings: CashierSettings): boolean {
  return settings.receipt?.auto_print !== false;
}

export function buildReceipt({
  cart,
  sale,
  settings,
  cashierName,
  receiptUrl,
  logo,
}: SaleForPrint): ReceiptData {
  const t = totals(cart);
  const notes = kasbonNotes(sale.payments);
  const customer = sale.customer?.name ?? cart.customer?.name;
  const qrUrl = receiptQr(settings, receiptUrl);
  const adv = advancedParts(settings, cart, sale);
  return {
    ...receiptHeader(settings, cart.identity.outlet_code, cashierName),
    receiptNo: displayReceiptNo(sale.number, settings.receipt?.number_prefix),
    ...(adv.sequence ? { sequence: adv.sequence } : {}),
    issuedAt: formatIssuedAt(sale.paid_at, settings.timezone),
    ...(customer ? { customer } : {}),
    ...(customer && adv.customerAddress ? { customerAddress: adv.customerAddress } : {}),
    lines: activeLines(cart).map((l, i) => {
      // CORE-09 criterion 3: the options are on the receipt; the note too (e.g. "es terpisah").
      const options = [modifierText(l.modifiers), l.note, ...receiptLineDetails(l)].filter((x) => x !== "");
      return {
        name: l.variant_name ? `${l.product_name} ${l.variant_name}` : l.product_name,
        qty: l.qty_milli / 1000,
        unitPrice: l.unit_price + modifiersTotal(l.modifiers),
        total: t.lines[i].gross,
        options: options.length > 0 ? options : undefined,
      };
    }),
    ...(adv.totalQty !== undefined ? { totalQty: adv.totalQty } : {}),
    subtotal: t.subtotal,
    discount: t.discount_total || undefined,
    serviceFee: t.service_charge_total || undefined,
    tax: t.tax_total || undefined,
    ...chargeRows(cart.pricing, cart.order_type, t, settings.receipt?.hide_tax_percent === true),
    ...(t.tax_total && adv.taxPercent ? { taxPercent: adv.taxPercent } : {}),
    rounding: t.rounding || undefined,
    total: t.total,
    // Each payment as handed over (cash before change), then the change (the generator's sample does the same).
    payments: sale.payments?.length
      ? sale.payments.map((p) => ({ method: p.method_name, amount: p.tendered ?? p.amount }))
      : [{ method: "Tunai", amount: sale.tendered }],
    change: sale.change || undefined,
    ...(notes.length > 0 || adv.notes ? { notes: [...notes, ...(adv.notes ?? [])] } : {}),
    ...(adv.signature ? { signature: true } : {}),
    ...(qrUrl ? { qrUrl } : {}),
    ...(logo && settings.receipt?.show_logo !== false ? { logo } : {}),
  };
}
