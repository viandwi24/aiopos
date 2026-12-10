// Receipt layout: order data in, ESC/POS bytes out (CORE-21). Pure: no clock, no locale, no I/O, so the
// same data always gives the same bytes and the output is pinned by snapshot tests.
// Money is whole rupiah. Dates arrive already formatted by the caller (store timezone), as text.

import { EscPosBuilder } from "./escpos";

export type PaperWidth = 58 | 80;
export const COLUMNS: Record<PaperWidth, 32 | 48> = { 58: 32, 80: 48 };

export interface ReceiptLine {
  name: string;
  qty: number;
  /** Unit price in rupiah. */
  unitPrice: number;
  /** Line total in rupiah (includes option surcharges). */
  total: number;
  /** One per chosen option, e.g. "Es batu" or "Pedas". */
  options?: string[];
}

export interface ReceiptPayment {
  /** Label printed as is, e.g. "Tunai", "QRIS". */
  method: string;
  amount: number;
}

export interface ReceiptData {
  businessName: string;
  outletName?: string;
  address?: string;
  receiptNo: string;
  /** Advanced option "nomor urut": the day's counter taken from the receipt number, printed under the number. */
  sequence?: string;
  /** Already formatted, e.g. "2026-12-08 14:05". */
  issuedAt: string;
  cashier?: string;
  /** Customer name (CORE-30). Never the phone number (receipts.md invariant 2). */
  customer?: string;
  /** Advanced option "alamat pelanggan": printed under the customer name. Paper only (never on the public link). */
  customerAddress?: string;
  /** A document that is not a sale, printed large under the header, e.g. "REFUND" (CORE-24). */
  banner?: string;
  /** The receipt a refund belongs to, printed under the banner. */
  refersTo?: string;
  lines: ReceiptLine[];
  /** Advanced option "total kuantitas": the sum of the line quantities, printed before the subtotal. */
  totalQty?: number;
  subtotal: number;
  discount?: number;
  serviceFee?: number;
  /** Extra named fees (PAR-16), one row each after the service charge. */
  fees?: { label: string; amount: number }[];
  tax?: number;
  /** Several named taxes (PAR-16): one row each, replacing the single `tax` row. */
  taxes?: { label: string; amount: number }[];
  /** The tax rate as text without the sign ("11", "5.5"): the tax row reads "Pajak (11%)". Left out: "Pajak". */
  taxPercent?: string;
  rounding?: number;
  total: number;
  payments: ReceiptPayment[];
  change?: number;
  /** Extra rows after the payments, already formatted, e.g. "Jatuh tempo" or "Sisa kasbon" (CORE-20). */
  notes?: ReceiptNote[];
  /** Advanced option "tanda tangan kasbon": an empty box to sign under a sale that was put on kasbon. */
  signature?: boolean;
  footer?: string;
  /** Digital receipt link; printed as a QR code. */
  qrUrl?: string;
  /** Logo already reduced to black and white at settings time: 1 = black, `widthBytes` bytes per row. */
  logo?: { widthBytes: number; rows: number; data: Uint8Array };
}

export interface ReceiptNote {
  label: string;
  value: string;
}

export interface RenderOptions {
  paper: PaperWidth;
  /** Reprint from history: marked "SALINAN" (docs/architecture/devices-and-printing.md 4.2). */
  copy?: boolean;
  /** Printers without the QR command get the link as text. Default "native". */
  qr?: "native" | "text";
  /** Cut after the receipt. Default true. */
  cut?: boolean;
}

/** The number as the paper shows it: the owner's display prefix in front, the stored number untouched. */
export function displayReceiptNo(number: string, prefix?: string): string {
  return `${prefix ?? ""}${number}`;
}

/** The day's counter of `{outlet}-{device}-{YYMMDD}-{urut}` without leading zeros; "" for any other shape. */
export function receiptSequence(number: string): string {
  const m = /-(\d+)$/.exec(number);
  if (!m) return "";
  return m[1].replace(/^0+(?=\d)/, "");
}

/** `11` or `5.5` from basis points; used by every place that labels the tax row. */
export function taxPercentText(taxRateBp: number): string {
  const whole = Math.trunc(taxRateBp / 100);
  const frac = taxRateBp % 100;
  return frac === 0 ? String(whole) : `${whole}.${String(frac).padStart(2, "0")}`.replace(/0+$/, "");
}

/** `Rp12.500`, no space, no decimals; negative as `-Rp1.000`. */
export function idr(amount: number): string {
  // Like the shared formatter will: never round silently (ADR-0006). Swap for formatIDR once it exists.
  if (!Number.isSafeInteger(amount)) throw new RangeError("amount must be a whole number of rupiah");
  const n = Math.abs(amount);
  const body = String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ".");
  return `${amount < 0 && n > 0 ? "-" : ""}Rp${body}`;
}

/** Break text at spaces into lines of at most `width`; a word longer than a line is split. */
export function wrap(text: string, width: number): string[] {
  const out: string[] = [];
  for (const para of text.split("\n")) {
    let cur = "";
    for (let word of para.split(/\s+/).filter(Boolean)) {
      while (word.length > width) {
        if (cur) {
          out.push(cur);
          cur = "";
        }
        out.push(word.slice(0, width));
        word = word.slice(width);
      }
      if (!cur) cur = word;
      else if (cur.length + 1 + word.length <= width) cur += ` ${word}`;
      else {
        out.push(cur);
        cur = word;
      }
    }
    if (cur || para === "") out.push(cur);
  }
  return out;
}

/** The job every print starts with: ESC @ clears whatever a half-finished earlier job left behind. */
export function renderReceipt(data: ReceiptData, opts: RenderOptions): Uint8Array {
  const cols = COLUMNS[opts.paper];
  const b = new EscPosBuilder(cols).init();
  const rule = "-".repeat(cols);
  const center = (text: string, bold = false): void => {
    b.align("center");
    if (bold) b.bold(true);
    for (const l of wrap(text, cols)) b.line(l);
    if (bold) b.bold(false);
    b.align("left");
  };
  const row = (left: string, right: string, bold = false): void => {
    if (bold) b.bold(true);
    const room = cols - right.length - 1;
    const parts = left.length <= room ? [left] : wrap(left, Math.max(room, 1));
    const last = parts.pop() ?? "";
    for (const p of parts) b.line(p);
    b.row(last, right);
    if (bold) b.bold(false);
  };

  if (data.logo) {
    b.align("center").image(data.logo.widthBytes, data.logo.rows, data.logo.data).align("left");
  }
  center(data.businessName, true);
  if (data.outletName) center(data.outletName);
  if (data.address) center(data.address);
  b.line(rule);
  row("No", data.receiptNo);
  if (data.sequence) row("No. urut", data.sequence);
  row("Tanggal", data.issuedAt);
  if (data.cashier) row("Kasir", data.cashier);
  if (data.customer) row("Pelanggan", data.customer);
  if (data.customer && data.customerAddress) {
    for (const part of wrap(data.customerAddress, cols - 2)) b.line(`  ${part}`);
  }
  if (opts.copy) center("*** SALINAN ***", true);
  if (data.banner) center(`*** ${data.banner} ***`, true);
  if (data.refersTo) row("Struk asal", data.refersTo);
  b.line(rule);

  for (const l of data.lines) {
    for (const part of wrap(l.name, cols)) b.line(part);
    row(`  ${l.qty} x ${idr(l.unitPrice)}`, idr(l.total));
    for (const o of l.options ?? []) for (const part of wrap(`+ ${o}`, cols - 2)) b.line(`  ${part}`);
  }
  b.line(rule);

  if (data.totalQty !== undefined) row("Total qty", String(data.totalQty));
  row("Subtotal", idr(data.subtotal));
  if (data.discount) row("Diskon", idr(-Math.abs(data.discount)));
  if (data.serviceFee) row("Biaya layanan", idr(data.serviceFee));
  for (const f of data.fees ?? []) if (f.amount) row(f.label, idr(f.amount));
  for (const t of data.taxes ?? []) if (t.amount) row(t.label, idr(t.amount));
  if (data.tax && !(data.taxes && data.taxes.length > 0))
    row(data.taxPercent ? `Pajak (${data.taxPercent}%)` : "Pajak", idr(data.tax));
  if (data.rounding) row("Pembulatan", idr(data.rounding));
  b.line(rule);
  row("TOTAL", idr(data.total), true);
  for (const p of data.payments) row(p.method, idr(p.amount));
  if (data.change) row("Kembalian", idr(data.change));
  for (const n of data.notes ?? []) row(n.label, n.value);

  if (data.signature) {
    b.line();
    b.line("Tanda tangan,");
    b.line();
    b.line();
    b.line("-".repeat(Math.min(cols, 20)));
  }

  if (data.footer) {
    b.line(rule);
    center(data.footer);
  }
  if (data.qrUrl) {
    b.line();
    if ((opts.qr ?? "native") === "native") b.align("center").qr(data.qrUrl).align("left");
    else center(data.qrUrl);
  }
  b.feed(opts.cut === false ? 1 : 3);
  if (opts.cut !== false) b.cut();
  return b.build();
}
