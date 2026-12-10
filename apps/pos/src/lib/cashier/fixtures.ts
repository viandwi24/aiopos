// Small, made-up business used by tests and the demo seed. Not real data: no secrets, no real shop.

import type { Cart, CartLine, CashierSettings, CatalogProduct, DeviceIdentity, Pricing } from "./types";

export const IDENTITY: DeviceIdentity = {
  business_id: "0193a6f2-0000-7000-8000-000000000001",
  outlet_id: "0193a6f2-0000-7000-8000-000000000002",
  device_id: "0193a6f2-0000-7000-8000-000000000003",
  outlet_code: "KMG",
  device_code: "K1",
};

export const CASHIER = { membership_id: "0193a6f2-0000-7000-8000-000000000010", display_name: "Sari" };

export const NO_TAX: Pricing = {
  tax_rate_bp: 0,
  tax_inclusive: false,
  tax_includes_service: false,
  service_charge_bp: 0,
  service_order_types: [],
  rounding_mode: "none",
  rounding_unit: 1,
};

export const SETTINGS: CashierSettings = {
  ...NO_TAX,
  timezone: "Asia/Jakarta",
  order_types_enabled: true,
  default_order_type: "dine_in",
  shift_required: true,
};

const uuid = (n: number): string => `0193a6f2-1000-7000-8000-${String(n).padStart(12, "0")}`;

export function product(n: number, name: string, price: number, extra: Partial<CatalogProduct> = {}) {
  return {
    id: uuid(n),
    name,
    category_id: null,
    kind: "item",
    tax_exempt: false,
    track_stock: true,
    variants: [
      {
        id: uuid(n + 500),
        name: "Standar",
        sku: `SKU-${n}`,
        barcode: null,
        price,
        is_default: true,
      },
    ],
    ...extra,
  } satisfies CatalogProduct;
}

export function emptyCart(pricing: Pricing = NO_TAX): Cart {
  return {
    id: uuid(900),
    number: "KMG-K1-261206-0001",
    identity: IDENTITY,
    created_by: CASHIER.membership_id,
    created_at: "2026-12-06T03:00:00.000Z",
    order_type: "dine_in",
    pricing,
    lines: [],
  };
}

export function line(n: number, price: number, qtyMilli = 1000, extra: Partial<CartLine> = {}): CartLine {
  return {
    id: uuid(700 + n),
    product_id: uuid(n),
    variant_id: uuid(n + 500),
    product_name: `Produk ${n}`,
    variant_name: "",
    category_id: null,
    qty_milli: qtyMilli,
    unit_price: price,
    tax_exempt: false,
    note: "",
    status: "active",
    created_at: "2026-12-06T03:00:00.000Z",
    ...extra,
  };
}
