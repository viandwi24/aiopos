// The settings form (A-13, #152): rates typed as percent but stored as basis points, the patch of only the
// changed fields, and the checks the server makes (same bounds as the database). No tax rate is suggested
// here: the owner types the rate of their own business (AGENTS.md hard rule 8).
import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";

export type Settings = Schemas["Settings"];
export type SettingsPatch = Schemas["UpdateSettingsRequest"];
export type OrderType = Settings["service_order_types"][number];
export type RoundingMode = Settings["rounding_mode"];
export type RoundingUnit = Settings["rounding_unit"];

export const ORDER_TYPES: readonly OrderType[] = ["dine_in", "takeaway", "delivery"];
export const ROUNDING_MODES: readonly RoundingMode[] = ["none", "down", "up", "nearest"];
export const ROUNDING_UNITS: readonly RoundingUnit[] = [1, 100, 500, 1000];
export const MAX_FOOTER = 200;
export const MAX_RECEIPT_PREFIX = 10;
/** The advanced receipt switches (PAR-19, "Lanjutan" panel); all off by default. */
export const ADVANCED_SWITCHES = [
  "receipt_show_total_qty",
  "receipt_hide_tax_percent",
  "receipt_show_customer_address",
  "receipt_show_debt_signature",
  "receipt_show_points",
  "receipt_show_sequence",
] as const;
export type AdvancedSwitch = (typeof ADVANCED_SWITCHES)[number];
const PREFIX_PATTERN = /^[A-Za-z0-9-]{0,10}$/;

const v = messages.settings.validation;

/**
 * "11" → 1100, "11,5" → 1150, "0,25" → 25. Whole digits and at most two decimals (comma or dot), 0 to 100;
 * anything else is null. Done on the text, not with floats, so 0,29 is exactly 29.
 */
export function percentToBp(text: string): number | null {
  const s = text.trim().replace(",", ".");
  const match = /^(\d{1,3})(?:\.(\d{1,2}))?$/.exec(s);
  if (!match) return null;
  const whole = Number(match[1]);
  const frac = Number((match[2] ?? "").padEnd(2, "0"));
  const bp = whole * 100 + frac;
  return bp <= 10000 ? bp : null;
}

/** 1100 → "11", 1150 → "11,5", 25 → "0,25". */
export function bpToPercent(bp: number): string {
  const whole = Math.floor(bp / 100);
  const frac = bp % 100;
  if (frac === 0) return String(whole);
  return `${whole},${String(frac).padStart(2, "0").replace(/0$/, "")}`;
}

/** Digits of a rupiah amount typed with dots or spaces ("50.000" → 50000); null when it is not one. */
export function rupiahInput(text: string): number | null {
  const s = text.trim().replace(/^Rp/i, "").replace(/[.\s]/g, "");
  if (!/^\d{1,13}$/.test(s)) return null;
  const n = Number(s);
  return Number.isSafeInteger(n) ? n : null;
}

/** What the form edits: the rates and amounts as typed text, the rest as the server's values. */
export interface TaxRow {
  id?: string;
  name: string;
  /** Percent as typed ("10", "2,5"). */
  rate: string;
  compound: boolean;
}

export interface FeeRow {
  id?: string;
  name: string;
  kind: "percent" | "amount";
  /** `percent`: percent as typed; `amount`: rupiah as typed. */
  value: string;
  taxable: boolean;
  order_types: OrderType[];
  /** `product_flag`: only lines of products with the fee flag (PAR-16). */
  applies_to: "all" | "product_flag";
}

export const MAX_EXTRA_TAXES = 5;
export const MAX_FEES = 10;

export interface SettingsDraft {
  /** The name of the default tax (the one `tax_rate` sets). */
  tax_name: string;
  /** Further named taxes (PAR-16); empty means one tax. */
  extra_taxes: TaxRow[];
  /** Extra fees (PAR-16); empty means none. */
  fees: FeeRow[];
  tax_rate: string;
  tax_inclusive: boolean;
  tax_includes_service: boolean;
  service_charge: string;
  service_order_types: OrderType[];
  rounding_mode: RoundingMode;
  rounding_unit: RoundingUnit;
  order_types_enabled: boolean;
  require_shift: boolean;
  blind_close: boolean;
  cash_variance_note_threshold: string;
  auto_lock_minutes: string;
  receipt_show_logo: boolean;
  receipt_show_address: boolean;
  receipt_show_cashier: boolean;
  receipt_show_qr: boolean;
  receipt_footer: string;
  receipt_auto_print: boolean;
  receipt_show_total_qty: boolean;
  receipt_hide_tax_percent: boolean;
  receipt_show_customer_address: boolean;
  receipt_show_debt_signature: boolean;
  receipt_show_points: boolean;
  receipt_show_sequence: boolean;
  receipt_number_prefix: string;
}

export function draftOf(s: Settings): SettingsDraft {
  return {
    tax_name: s.tax_name,
    extra_taxes: s.extra_taxes.map((t) => ({
      id: t.id,
      name: t.name,
      rate: bpToPercent(t.rate_bp),
      compound: t.compound,
    })),
    fees: s.fees.map((x) => ({
      id: x.id,
      name: x.name,
      kind: x.kind,
      value: x.kind === "percent" ? bpToPercent(x.value) : String(x.value),
      taxable: x.taxable,
      order_types: ORDER_TYPES.filter((t) => x.order_types.includes(t)),
      applies_to: x.applies_to === "product_flag" ? "product_flag" : "all",
    })),
    tax_rate: bpToPercent(s.tax_rate_bp),
    tax_inclusive: s.tax_inclusive,
    tax_includes_service: s.tax_includes_service,
    service_charge: bpToPercent(s.service_charge_bp),
    service_order_types: ORDER_TYPES.filter((t) => s.service_order_types.includes(t)),
    rounding_mode: s.rounding_mode,
    rounding_unit: s.rounding_unit,
    order_types_enabled: s.order_types_enabled,
    require_shift: s.require_shift,
    blind_close: s.blind_close,
    cash_variance_note_threshold: String(s.cash_variance_note_threshold),
    auto_lock_minutes: String(s.auto_lock_minutes),
    receipt_show_logo: s.receipt_show_logo,
    receipt_show_address: s.receipt_show_address,
    receipt_show_cashier: s.receipt_show_cashier,
    receipt_show_qr: s.receipt_show_qr,
    receipt_footer: s.receipt_footer,
    receipt_auto_print: s.receipt_auto_print,
    receipt_show_total_qty: s.receipt_show_total_qty,
    receipt_hide_tax_percent: s.receipt_hide_tax_percent,
    receipt_show_customer_address: s.receipt_show_customer_address,
    receipt_show_debt_signature: s.receipt_show_debt_signature,
    receipt_show_points: s.receipt_show_points,
    receipt_show_sequence: s.receipt_show_sequence,
    receipt_number_prefix: s.receipt_number_prefix,
  };
}

export type DraftErrors = Partial<Record<keyof SettingsDraft, string>>;

/**
 * The fields that differ from the server's copy, ready for `PATCH /settings`, or the errors when a typed value
 * is not valid. Only the fields that changed are sent: the server writes nothing for a request without change.
 */
export function patchOf(
  saved: Settings,
  draft: SettingsDraft,
): { ok: true; patch: SettingsPatch } | { ok: false; errors: DraftErrors } {
  const errors: DraftErrors = {};
  const tax = percentToBp(draft.tax_rate);
  if (tax === null) errors.tax_rate = v.percent;
  const service = percentToBp(draft.service_charge);
  if (service === null) errors.service_charge = v.percent;
  const threshold = rupiahInput(draft.cash_variance_note_threshold);
  if (threshold === null) errors.cash_variance_note_threshold = v.rupiah;
  const lock = /^\d{1,3}$/.test(draft.auto_lock_minutes.trim())
    ? Number(draft.auto_lock_minutes.trim())
    : null;
  if (lock === null || lock < 1 || lock > 240) errors.auto_lock_minutes = v.lock;
  if ([...draft.receipt_footer].length > MAX_FOOTER) errors.receipt_footer = v.footer;
  if (!PREFIX_PATTERN.test(draft.receipt_number_prefix.trim())) errors.receipt_number_prefix = v.prefix;
  const taxName = draft.tax_name.trim();
  if (taxName === "" || [...taxName].length > 40) errors.tax_name = v.name;
  const extraTaxes: Settings["extra_taxes"] = [];
  for (const t of draft.extra_taxes) {
    const rate = percentToBp(t.rate);
    if (t.name.trim() === "" || [...t.name.trim()].length > 40 || rate === null) {
      errors.extra_taxes = v.extraTax;
      break;
    }
    extraTaxes.push({
      ...(t.id ? { id: t.id } : {}),
      name: t.name.trim(),
      rate_bp: rate,
      compound: t.compound,
    });
  }
  if (draft.tax_inclusive && draft.extra_taxes.some((t) => t.compound))
    errors.extra_taxes = v.compoundInclusive;
  if (draft.extra_taxes.length > MAX_EXTRA_TAXES) errors.extra_taxes = v.tooMany;
  const fees: Settings["fees"] = [];
  for (const x of draft.fees) {
    const value = x.kind === "percent" ? percentToBp(x.value) : rupiahInput(x.value);
    if (x.name.trim() === "" || [...x.name.trim()].length > 40 || value === null) {
      errors.fees = v.fee;
      break;
    }
    fees.push({
      ...(x.id ? { id: x.id } : {}),
      name: x.name.trim(),
      kind: x.kind,
      value,
      taxable: x.taxable,
      order_types: ORDER_TYPES.filter((t) => x.order_types.includes(t)),
      ...(x.applies_to === "product_flag" ? { applies_to: "product_flag" as const } : {}),
    });
  }
  if (draft.fees.length > MAX_FEES) errors.fees = v.tooMany;
  if (Object.keys(errors).length > 0) return { ok: false, errors };

  const next: Settings = {
    ...saved,
    tax_name: taxName,
    extra_taxes: extraTaxes,
    fees,
    tax_rate_bp: tax as number,
    tax_inclusive: draft.tax_inclusive,
    tax_includes_service: draft.tax_includes_service,
    service_charge_bp: service as number,
    service_order_types: ORDER_TYPES.filter((t) => draft.service_order_types.includes(t)),
    rounding_mode: draft.rounding_mode,
    rounding_unit: draft.rounding_unit,
    order_types_enabled: draft.order_types_enabled,
    require_shift: draft.require_shift,
    blind_close: draft.blind_close,
    cash_variance_note_threshold: threshold as number,
    auto_lock_minutes: lock as number,
    receipt_show_logo: draft.receipt_show_logo,
    receipt_show_address: draft.receipt_show_address,
    receipt_show_cashier: draft.receipt_show_cashier,
    receipt_show_qr: draft.receipt_show_qr,
    receipt_footer: draft.receipt_footer,
    receipt_auto_print: draft.receipt_auto_print,
    receipt_show_total_qty: draft.receipt_show_total_qty,
    receipt_hide_tax_percent: draft.receipt_hide_tax_percent,
    receipt_show_customer_address: draft.receipt_show_customer_address,
    receipt_show_debt_signature: draft.receipt_show_debt_signature,
    receipt_show_points: draft.receipt_show_points,
    receipt_show_sequence: draft.receipt_show_sequence,
    receipt_number_prefix: draft.receipt_number_prefix.trim(),
  };
  const patch: Record<string, unknown> = {};
  for (const key of Object.keys(next) as (keyof Settings)[]) {
    const before = saved[key];
    const after = next[key];
    const same =
      key === "extra_taxes" || key === "fees"
        ? sameList(before, after)
        : Array.isArray(before) && Array.isArray(after)
          ? before.length === after.length && before.every((x) => (after as unknown[]).includes(x))
          : before === after;
    if (!same) patch[key] = after;
  }
  return { ok: true, patch: patch as SettingsPatch };
}

/** Lists of taxes or fees are ordered (taxes are computed in order), so they compare entry by entry. */
function sameList(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

/** True when the draft would change something (also when a typed value is not valid yet). */
export function isDirty(saved: Settings, draft: SettingsDraft): boolean {
  const result = patchOf(saved, draft);
  return !result.ok || Object.keys(result.patch).length > 0;
}

/** Which form field a server field name belongs to (422 `errors`). */
export const SERVER_FIELDS: Record<string, keyof SettingsDraft> = {
  tax_name: "tax_name",
  extra_taxes: "extra_taxes",
  fees: "fees",
  tax_rate_bp: "tax_rate",
  service_charge_bp: "service_charge",
  cash_variance_note_threshold: "cash_variance_note_threshold",
  auto_lock_minutes: "auto_lock_minutes",
  receipt_footer: "receipt_footer",
  receipt_number_prefix: "receipt_number_prefix",
  rounding_mode: "rounding_mode",
  rounding_unit: "rounding_unit",
  service_order_types: "service_order_types",
};
