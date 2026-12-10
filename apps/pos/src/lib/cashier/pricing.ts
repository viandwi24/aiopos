// Several taxes and extra fees on an order (PAR-16): the copy an order carries (CORE-13 rule 6), how it is read back from
// stored rows and server data, and how it becomes input of `computeOrder`. No arithmetic here: money comes only from
// @pos/contracts (hard rule 2). With neither list every function answers "nothing", and the order is priced as before.

import { type FeeInput, feeApplies, type TaxInput } from "@pos/contracts";
import type { OrderType, Pricing, PricingFee, PricingTax } from "./types";

const ORDER_TYPES: ReadonlyArray<string> = ["dine_in", "takeaway", "delivery"];

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);

/** The lists of a pricing block as fields to spread into a stored order's `ext` or a push payload; none when empty. */
export function chargeFields(p: Pricing): { taxes?: PricingTax[]; fees?: PricingFee[] } {
  return {
    ...(p.taxes && p.taxes.length > 0 ? { taxes: p.taxes.map((t) => ({ ...t })) } : {}),
    ...(p.fees && p.fees.length > 0
      ? { fees: p.fees.map((f) => ({ ...f, ...(f.order_types ? { order_types: [...f.order_types] } : {}) })) }
      : {}),
  };
}

/** A pricing block copied (the cart keeps its own copy of the settings). */
export function copyPricing(p: Pricing): Pricing {
  return {
    tax_rate_bp: p.tax_rate_bp,
    tax_inclusive: p.tax_inclusive,
    tax_includes_service: p.tax_includes_service,
    service_charge_bp: p.service_charge_bp,
    service_order_types: [...p.service_order_types],
    rounding_mode: p.rounding_mode,
    rounding_unit: p.rounding_unit,
    ...chargeFields(p),
  };
}

function readTax(d: unknown): PricingTax | null {
  if (!isData(d) || typeof d.name !== "string" || d.name === "") return null;
  const rate = int(d.rate_bp);
  if (rate === null || rate < 0 || rate > 10000) return null;
  return { name: d.name, rate_bp: rate, ...(d.compound === true ? { compound: true } : {}) };
}

function readFee(d: unknown): PricingFee | null {
  if (!isData(d) || typeof d.name !== "string" || d.name === "") return null;
  const value = int(d.value);
  if ((d.kind !== "percent" && d.kind !== "amount") || value === null || value < 0) return null;
  const types = Array.isArray(d.order_types)
    ? (d.order_types.filter((t) => typeof t === "string" && ORDER_TYPES.includes(t)) as OrderType[])
    : [];
  return {
    name: d.name,
    kind: d.kind,
    value,
    ...(d.taxable === true ? { taxable: true } : {}),
    ...(d.after_rounding === true ? { after_rounding: true } : {}),
    ...(d.applies_to === "product_flag" ? { applies_to: "product_flag" as const } : {}),
    ...(types.length > 0 ? { order_types: types } : {}),
  };
}

/**
 * Taxes and fees from stored ext or server data, and whether any entry did not read (`dropped`). A caller that takes
 * settings from the server must refuse the whole block when `dropped`, not compute with part of it.
 */
export function readChargesChecked(d: unknown): {
  charges: { taxes?: PricingTax[]; fees?: PricingFee[] };
  dropped: number;
} {
  if (!isData(d)) return { charges: {}, dropped: 0 };
  const rawTaxes = Array.isArray(d.taxes) ? d.taxes : [];
  const rawFees = Array.isArray(d.fees) ? d.fees : [];
  const taxes = rawTaxes.map(readTax).filter((t): t is PricingTax => t !== null);
  const fees = rawFees.map(readFee).filter((f): f is PricingFee => f !== null);
  return {
    charges: { ...(taxes.length > 0 ? { taxes } : {}), ...(fees.length > 0 ? { fees } : {}) },
    dropped: rawTaxes.length - taxes.length + (rawFees.length - fees.length),
  };
}

/**
 * Taxes and fees from stored ext or server data; an entry that does not read is dropped, not guessed.
 * Callers that must not lose entries (settings sync) use readChargesChecked and reject on `dropped`.
 */
export function readCharges(d: unknown): { taxes?: PricingTax[]; fees?: PricingFee[] } {
  return readChargesChecked(d).charges;
}

/** A whole pricing block as the server sends it (a quote's copy); null when it does not read. */
export function readPricing(d: unknown): Pricing | null {
  if (!isData(d)) return null;
  const tax = int(d.tax_rate_bp);
  const service = int(d.service_charge_bp);
  const unit = int(d.rounding_unit);
  const mode = ["none", "down", "up", "nearest"].find((m) => m === d.rounding_mode);
  if (tax === null || service === null || unit === null || unit < 1 || !mode) return null;
  return {
    tax_rate_bp: tax,
    tax_inclusive: d.tax_inclusive === true,
    tax_includes_service: d.tax_includes_service === true,
    service_charge_bp: service,
    service_order_types: (Array.isArray(d.service_order_types) ? d.service_order_types : []).filter(
      (t): t is OrderType => typeof t === "string" && ORDER_TYPES.includes(t),
    ),
    rounding_mode: mode as Pricing["rounding_mode"],
    rounding_unit: unit,
    ...readCharges(d),
  };
}

/**
 * The taxes and fees of the pricing block for `computeOrder`: every tax, and the fees that apply to this order type.
 * Empty (nothing to spread) for a business with one tax and no fee.
 */
export function moneyCharges(
  p: Pricing,
  orderType: OrderType | null,
): { taxes?: TaxInput[]; fees?: FeeInput[] } {
  const fees = (p.fees ?? []).filter((f) => feeApplies(orderType, f.order_types));
  return {
    ...(p.taxes && p.taxes.length > 0
      ? { taxes: p.taxes.map((t) => ({ rate_bp: t.rate_bp, ...(t.compound ? { compound: true } : {}) })) }
      : {}),
    ...(fees.length > 0
      ? {
          fees: fees.map((f) => ({
            kind: f.kind,
            value: f.value,
            ...(f.taxable ? { taxable: true } : {}),
            ...(f.after_rounding ? { after_rounding: true } : {}),
            ...(f.applies_to === "product_flag" ? { flag_only: true } : {}),
          })),
        }
      : {}),
  };
}

/** The fees that apply to an order type, in the order `computeOrder` returns their amounts (`fee_lines`). */
export function appliedFees(p: Pricing, orderType: OrderType | null): PricingFee[] {
  return (p.fees ?? []).filter((f) => feeApplies(orderType, f.order_types));
}

/**
 * The named rows a receipt shows for several taxes and fees (PAR-16), from the result of `computeOrder` on this
 * pricing. A tax row reads "Nama (10%)" unless `hidePercent`. Nothing for one tax and no fee.
 */
export function chargeRows(
  p: Pricing,
  orderType: OrderType | null,
  result: { tax_lines?: number[]; fee_lines?: number[] },
  hidePercent = false,
): { taxes?: { label: string; amount: number }[]; fees?: { label: string; amount: number }[] } {
  const taxes = result.tax_lines && p.taxes ? p.taxes : [];
  const fees = result.fee_lines ? appliedFees(p, orderType) : [];
  return {
    ...(taxes.length > 0
      ? {
          taxes: taxes.map((t, i) => ({
            label: hidePercent ? t.name : `${t.name} (${rateText(t.rate_bp)}%)`,
            amount: result.tax_lines?.[i] ?? 0,
          })),
        }
      : {}),
    ...(fees.length > 0
      ? { fees: fees.map((f, i) => ({ label: f.name, amount: result.fee_lines?.[i] ?? 0 })) }
      : {}),
  };
}

/** Basis points as percent text without the sign: 1000 -> "10", 550 -> "5.5". Formatting only. */
function rateText(bp: number): string {
  const whole = Math.trunc(bp / 100);
  const frac = String(bp % 100)
    .padStart(2, "0")
    .replace(/0+$/, "");
  return frac === "" ? `${whole}` : `${whole}.${frac}`;
}
