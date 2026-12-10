// Shapes of the cashier screen. Rows that come from the server (products, categories) are read from the
// local store, never fetched here (apps/pos/AGENTS.md). Where the contract has no shape yet, the
// assumption is written next to the type and listed in the PR.

import type { RoundingMode } from "@pos/contracts";
import type { Approval } from "@pos/sync";
import type { DeviceRole } from "../roles/role";
import type { OpenRef } from "./openbill";

export type OrderType = "dine_in" | "takeaway" | "delivery";

/** Set by pairing (CORE-04) in local meta `device`. Without it the cashier cannot number receipts. */
export interface DeviceIdentity {
  business_id: string;
  outlet_id: string;
  device_id: string;
  /** Outlet code, 2 to 5 capitals (schema.sql outlets.code). Comes from `PairResult.outlet_code`. */
  outlet_code: string;
  /** Device code `K1`, `K12` (schema.sql devices.code). */
  device_code: string;
  /** What this device is (PKG-02, from `PairResult.role`); missing on a device paired before roles: a cashier. */
  role?: DeviceRole;
}

/** Who works at the device right now (PIN, CORE-05). `membership_id` becomes `created_by`. */
export interface CashierSession {
  membership_id: string;
  display_name: string;
}

/** Business settings copied onto every order when it is created (CORE-13 rule 6). */
export interface Pricing {
  tax_rate_bp: number;
  tax_inclusive: boolean;
  tax_includes_service: boolean;
  service_charge_bp: number;
  /** Order types that carry the service charge. */
  service_order_types: OrderType[];
  rounding_mode: RoundingMode;
  rounding_unit: number;
  /**
   * Several named taxes (PAR-16): the default tax first, then the extra ones, in the order they are computed. Absent
   * when the business has one tax, which `tax_rate_bp` then is; the order is priced exactly as before.
   */
  taxes?: PricingTax[];
  /** Extra named fees (PAR-16). Absent when there are none. */
  fees?: PricingFee[];
}

/** One tax of `Pricing.taxes`. `compound`: computed on the base plus the taxes before it. */
export interface PricingTax {
  name: string;
  rate_bp: number;
  compound?: boolean;
}

/** One extra fee of `Pricing.fees`. `order_types` empty or absent: every order. */
export interface PricingFee {
  name: string;
  kind: "percent" | "amount";
  value: number;
  taxable?: boolean;
  /** Added after rounding, never taxed (the shipping fee of an online shop order). */
  after_rounding?: boolean;
  /** "product_flag": the fee applies only to lines of products that carry the fee flag (PAR-16). Absent: every line. */
  applies_to?: "product_flag";
  order_types?: OrderType[];
}

/**
 * Receipt settings (CORE-21 rules 3 and 4): the `receipt` part of the "settings" entity, plus `paper` (local).
 * Every field is optional; the defaults are auto print on, 58 mm paper, no address and no footer.
 */
export interface ReceiptSettings {
  business_name?: string;
  outlet_name?: string;
  address?: string;
  footer?: string;
  /** CORE-21 rule 4: print by itself after payment. Default true. */
  auto_print?: boolean;
  /** CORE-21 rule 3 (`receipt_show_*`): what the receipt shows. Missing: shown (the server default). */
  show_logo?: boolean;
  /** The logo file (PAR-01); the device fetches its thumbnail once and prints it as a bitmap. */
  logo_file_id?: string;
  show_address?: boolean;
  show_cashier?: boolean;
  /** The QR code of the digital receipt link (CORE-22). Missing: not shown. */
  show_qr?: boolean;
  /**
   * Advanced options (PAR-19, "Lanjutan" panel). Every one is off or empty when missing, so a receipt does not
   * change until the owner turns it on; `hide_tax_percent` hides the percent that the tax row shows by default.
   */
  show_total_qty?: boolean;
  hide_tax_percent?: boolean;
  show_customer_address?: boolean;
  show_debt_signature?: boolean;
  show_points?: boolean;
  show_sequence?: boolean;
  /** Shown in front of the receipt number on paper; the stored number is never changed. */
  number_prefix?: string;
  /** Paper width in mm. Default 58. */
  paper?: 58 | 80;
}

/**
 * Business settings the cashier screen reads: the "settings" entity of sync (apps/api platform.DeviceSettings),
 * kept by `sync/apply.ts`. Until it has arrived the cashier does not sell (#142); there is no default tax rate.
 */
export interface CashierSettings extends Pricing {
  timezone: string;
  /** Retail businesses switch order types off (CORE-11 rule 6). */
  order_types_enabled: boolean;
  default_order_type: OrderType;
  /** CORE-25 rule 6: a business without a cash drawer switches the shift rule off. */
  shift_required: boolean;
  receipt?: ReceiptSettings;
}

export interface Category {
  id: string;
  name: string;
  position: number;
}

export interface CatalogVariant {
  id: string;
  name: string;
  sku: string;
  barcode: string | null;
  price: number;
  is_default: boolean;
}

export interface CatalogProduct {
  id: string;
  name: string;
  category_id: string | null;
  kind: "item" | "service";
  tax_exempt: boolean;
  /** The product carries the fee flag (PAR-16). Absent: no. */
  fee_flag?: boolean;
  track_stock: boolean;
  /** At least one. */
  variants: CatalogVariant[];
  /** Option groups in cashier order (CORE-09); only groups this device knows. Empty or missing: none. */
  modifier_group_ids?: string[];
  /** Photo thumbnail id (PAR-01); missing: no photo, the tile is the plain one. */
  image_file_id?: string;
}

/** One option of a group as the device has it (sync entity `modifier_group`, active options only). */
export interface ModifierOption {
  id: string;
  name: string;
  /** Rupiah added to the unit price, zero or more. */
  price_delta: number;
}

/** An option group (CORE-09 rule 1): `min_select` 1 or more means required. */
export interface ModifierGroup {
  id: string;
  name: string;
  min_select: number;
  max_select: number;
  options: ModifierOption[];
}

export interface Catalog {
  categories: Category[];
  products: CatalogProduct[];
  /** Live option groups by id. Missing in old tests: no product has options then. */
  modifierGroups?: Record<string, ModifierGroup>;
}

/**
 * An option chosen on a cart line: name and price copied when chosen (CORE-09 rule 4). This is also one item of
 * `modifiers` in the `order.complete` line (the contract leaves the item shape open; this is the shape we send).
 */
export interface LineModifier {
  group_id: string;
  group_name: string;
  modifier_id: string;
  name: string;
  price_delta: number;
}

/**
 * A discount on a line or on the whole order (CORE-12). Becomes one `discounts` row of `order.complete`; `id` is
 * the approval's `target_id`. `approval` is set only when the giver's own limit did not cover it.
 */
export interface CartDiscount {
  id: string;
  kind: "percent" | "amount";
  /** percent: basis points 1..10.000; amount: rupiah. */
  value: number;
  reason: string;
  /** Who gave it (the signed-in person at that moment). */
  created_by: string;
  created_at: string;
  approval: Approval | null;
  /** Size in basis points the approver's limit covered when approving; a bigger discount later needs a new PIN. */
  approved_bp?: number;
  /** Display name of the approver, for the screen only. */
  approver_name?: string;
  /**
   * Made by a module's own rules through the module host (promo, redeemed points). Only `ModuleHost.discount`
   * sets it; it is never derived from the reason text, so typing "modul:" in the manual sheet gives nothing.
   */
  module?: true;
}

export type LineStatus = "active" | "removed";

/** One cart line. A removed line stays in the list so the store row can be marked, never deleted. */
/** The unit a line is sold in (module retail.units). Missing: the line has no unit setup, as without the module. */
export interface LineUnit {
  /** The extra unit's id; null for the base unit of a variant that has unit settings. */
  id: string | null;
  name: string;
  /** How many base units one of this unit holds, in thousandths: 12000 = 12. The base unit is 1000. */
  factor_milli: number;
}

export interface CartLine {
  id: string;
  product_id: string;
  variant_id: string;
  product_name: string;
  variant_name: string;
  category_id: string | null;
  /** Quantity in thousandths: 1000 = 1, 1250 = 1,25 (three decimals, as the contract). */
  qty_milli: number;
  unit_price: number;
  tax_exempt: boolean;
  /** The product's fee flag when the line was added (PAR-16). Absent: no. */
  fee_flag?: boolean;
  note: string;
  status: LineStatus;
  created_at: string;
  /** Options chosen for this line (CORE-09). Missing: none. */
  modifiers?: LineModifier[];
  /** Line discount (CORE-12), at most one. */
  discount?: CartDiscount | null;
  /** Unit of the line (retail.units). Stock is taken in base units: `lineStockQty`. */
  unit?: LineUnit;
  /** The unit price before a quantity tier (only with `unit`); the tier price replaces `unit_price` while it applies. */
  base_price?: number;
}

export interface Cart {
  id: string;
  /** Receipt number `KMG-K1-261206-0042`. */
  number: string;
  identity: DeviceIdentity;
  created_by: string;
  created_at: string;
  order_type: OrderType | null;
  pricing: Pricing;
  lines: CartLine[];
  /** Order discount (CORE-12), at most one. */
  discount?: CartDiscount | null;
  /** Set while the cart is an open bill (CORE-14): its label, the saved base and what was paid already. */
  open?: OpenRef;
  /** The customer of the sale (CORE-30), copied when chosen; becomes `order.customer_id`. */
  customer?: CartCustomer | null;
}

/** The customer on a cart: id and what the screen and the receipt show (never the phone on paper). */
export interface CartCustomer {
  id: string;
  name: string;
  phone: string | null;
  /** Free-text address (PAR-19); printed under the name only when the business turned that on. */
  address?: string | null;
}

/** A ready-made discount (sync entity `discount_preset`): pre-fills the discount dialog (PAR-02). `value` is basis points for percent, rupiah for amount. */
export interface DiscountPreset {
  id: string;
  name: string;
  kind: "percent" | "amount";
  value: number;
  scope: "order" | "line" | "both";
  sort: number;
}

/** A payment method of the business (sync entity `payment_method`), as the pay screen offers it. */
export interface PaymentMethod {
  id: string;
  code: string;
  name: string;
  kind: "cash" | "qris" | "manual" | "receivable";
  sort: number;
}

/** One payment of a paid order, as the receipt and the history show it. */
export interface SalePayment {
  id: string;
  method_code: string;
  method_name: string;
  kind: "cash" | "manual" | "receivable" | "qris";
  amount: number;
  /** Kasbon only (CORE-20): YYYY-MM-DD. */
  due_date?: string;
  /** QRIS only (CORE-17): the paid bill this payment used. */
  intent_id?: string;
  /** Cash only. */
  tendered?: number;
  change_due?: number;
  reference?: string | null;
}

/** A cash drawer shift as kept on this device (schema.sql `shifts`). Only the open shift matters to the cashier. */
export interface Shift {
  id: string;
  business_id: string;
  outlet_id: string;
  device_id: string;
  status: "open" | "closed";
  opened_by: string;
  opened_at: string;
  opening_cash: number;
}

/** What the cashier sees after a paid order: the numbers on the "paid" screen and on the receipt. */
export interface Sale {
  order_id: string;
  number: string;
  total: number;
  /** Everything handed over: cash as given plus the other methods' amounts. */
  tendered: number;
  /** Change handed back (cash only). */
  change: number;
  paid_at: string;
  /** Each payment (CORE-19). Missing in old rows: one cash payment of `tendered`. */
  payments?: SalePayment[];
  /** Token of the digital receipt (CORE-22), made on the device when paid; missing in old rows. */
  receipt_token?: string;
  /** The customer of the sale, for the WhatsApp share (the phone never goes on paper). */
  customer?: CartCustomer | null;
}
