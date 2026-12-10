// The digital receipt (P-01, CORE-22) and the settings preview (CORE-21) both draw `ReceiptPreview` from @pos/ui,
// the same picture the cashier shows. These functions only reshape data; every amount comes from the API (or is a
// fixed sample), nothing is computed here.
import type { ApiClient, Schemas } from "@pos/contracts";
import { displayReceiptNo, type ReceiptData } from "@pos/ui/print";
import { messages } from "../messages/index.js";
import { dateTimeIn } from "../time.js";

export type PublicReceipt = Schemas["PublicReceipt"];

export type ReceiptLoad =
  | { kind: "ok"; receipt: PublicReceipt }
  | { kind: "not_found" }
  | { kind: "expired" }
  | { kind: "rate_limited"; retryAfter: number | null }
  | { kind: "error" };

/** Reads one public receipt. Never throws: a network failure is `error`. */
export async function loadPublicReceipt(client: ApiClient, token: string): Promise<ReceiptLoad> {
  try {
    const { data, error, response } = await client.GET("/public/receipts/{token}", {
      params: { path: { token } },
    });
    if (data) return { kind: "ok", receipt: data };
    const code = (error as { code?: unknown } | undefined)?.code;
    if (response.status === 404)
      return code === "receipt_expired" ? { kind: "expired" } : { kind: "not_found" };
    if (response.status === 429) {
      const wait = Number(response.headers.get("Retry-After"));
      return { kind: "rate_limited", retryAfter: Number.isFinite(wait) && wait > 0 ? wait : null };
    }
    // A malformed token is refused by the router before the handler: same page as an unknown one.
    if (response.status === 400) return { kind: "not_found" };
    return { kind: "error" };
  } catch {
    return { kind: "error" };
  }
}

const qtyNumber = (qty: string) => {
  const n = Number(qty);
  return Number.isFinite(n) ? n : 1;
};

/** The API receipt as the shared receipt picture wants it. */
export function receiptData(r: PublicReceipt): ReceiptData {
  return {
    businessName: r.business_name,
    outletName: r.outlet_name,
    ...(r.outlet_address ? { address: r.outlet_address } : {}),
    receiptNo: displayReceiptNo(r.number, r.number_prefix),
    ...(r.sequence ? { sequence: r.sequence } : {}),
    issuedAt: dateTimeIn(r.closed_at, r.time_zone),
    ...(r.cashier_name ? { cashier: r.cashier_name } : {}),
    lines: r.lines.map((l) => ({
      name: l.name,
      qty: qtyNumber(l.qty),
      unitPrice: l.unit_price,
      total: l.amount,
      ...(l.modifiers.length > 0 ? { options: [...l.modifiers] } : {}),
    })),
    ...(r.total_qty ? { totalQty: qtyNumber(r.total_qty) } : {}),
    subtotal: r.subtotal,
    discount: r.discount_total,
    serviceFee: r.service_charge_total,
    tax: r.tax_total,
    ...(r.taxes && r.taxes.length > 0
      ? {
          taxes: r.taxes.map((t) => ({
            label: t.rate_bp ? `${t.name} (${pct(t.rate_bp)}%)` : t.name,
            amount: t.amount,
          })),
        }
      : {}),
    ...(r.fees && r.fees.length > 0
      ? { fees: r.fees.map((f) => ({ label: f.name, amount: f.amount })) }
      : {}),
    ...(r.tax_percent && r.tax_total ? { taxPercent: r.tax_percent } : {}),
    rounding: r.rounding,
    total: r.total,
    payments: r.payments.map((p) => ({ method: p.method, amount: p.amount })),
    change: r.change,
    ...(r.footer ? { footer: r.footer } : {}),
  };
}

/** What the five receipt settings change in the preview (CORE-21 rule 3). */
export interface ReceiptOptions {
  receipt_show_logo: boolean;
  receipt_show_address: boolean;
  receipt_show_cashier: boolean;
  receipt_show_qr: boolean;
  receipt_footer: string;
  /** The advanced options (PAR-19); missing means off. */
  receipt_show_total_qty?: boolean;
  receipt_hide_tax_percent?: boolean;
  receipt_show_customer_address?: boolean;
  receipt_show_debt_signature?: boolean;
  receipt_show_points?: boolean;
  receipt_show_sequence?: boolean;
  receipt_number_prefix?: string;
}

/**
 * A fixed sample order drawn with the settings being edited. Amounts are constants (Rp18.000 + Rp15.000, tax 11%
 * added on top), not a calculation: the preview shows the layout, the cashier's money code decides real totals.
 */
export function sampleReceipt(
  o: ReceiptOptions,
  place: { businessName: string; outletName?: string; address?: string | null },
): ReceiptData {
  const t = messages.receipts.preview;
  const address = place.address?.trim() || t.sampleAddress;
  const footer = o.receipt_footer.trim();
  return {
    businessName: place.businessName || "—",
    outletName: place.outletName || t.sampleOutlet,
    ...(o.receipt_show_address ? { address } : {}),
    receiptNo: displayReceiptNo(t.sampleNumber, o.receipt_number_prefix?.trim()),
    ...(o.receipt_show_sequence ? { sequence: "42" } : {}),
    issuedAt: "9 Des 2026 19.42",
    ...(o.receipt_show_cashier ? { cashier: t.sampleCashier } : {}),
    ...(o.receipt_show_customer_address
      ? { customer: t.sampleCustomer, customerAddress: t.sampleCustomerAddress }
      : {}),
    lines: [
      { name: t.sampleItems.coffee, qty: 1, unitPrice: 18000, total: 18000, options: [t.sampleItems.option] },
      { name: t.sampleItems.toast, qty: 1, unitPrice: 15000, total: 15000 },
    ],
    ...(o.receipt_show_total_qty ? { totalQty: 2 } : {}),
    subtotal: 33000,
    tax: 3630,
    // The tax row says "Pajak (11%)" unless the owner hides the percent (the sample rate is a constant, not advice).
    ...(o.receipt_hide_tax_percent ? {} : { taxPercent: "11" }),
    total: 36630,
    payments: [{ method: t.cash, amount: 40000 }],
    change: 3370,
    ...(o.receipt_show_points ? { notes: [{ label: t.samplePoints, value: "120" }] } : {}),
    ...(o.receipt_show_debt_signature ? { signature: true } : {}),
    ...(footer ? { footer } : {}),
  };
}

/** 1000 -> "10", 550 -> "5.5": formatting of a stored rate only. */
function pct(bp: number): string {
  const frac = String(bp % 100)
    .padStart(2, "0")
    .replace(/0+$/, "");
  return frac === "" ? `${Math.trunc(bp / 100)}` : `${Math.trunc(bp / 100)}.${frac}`;
}
