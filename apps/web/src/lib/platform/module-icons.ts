/** One icon name per module key (the components are in module-icon-components.ts, which the unit tests cannot load). */
export const MODULE_ICONS = {
  "insights.daily_tally": "ChartBar",
  "fnb.tables": "Table",
  "fnb.kitchen": "CookingPot",
  "fnb.qr_order": "QrCode",
  "fnb.recipes": "Carrot",
  "inventory.purchasing": "ShoppingCart",
  "finance.accounting": "Books",
  "loyalty.promo": "Medal",
  "crm.broadcast": "Megaphone",
  "sales.online_orders": "Motorcycle",
  "sales.marketplace": "Storefront",
  "sales.storefront": "ShoppingBag",
  "staff.attendance": "CalendarCheck",
  "staff.commission": "HandCoins",
  "retail.price_types": "Tag",
  "retail.units": "Ruler",
  "retail.imei": "Barcode",
  "retail.bundles": "Package",
  "payments.piti_own": "Key",
  "example.note": "ChartBar",
} as const;

export type IconName = (typeof MODULE_ICONS)[keyof typeof MODULE_ICONS] | "PuzzlePiece";

/** The icon of a module; a key the app does not know gets the puzzle piece. */
export function moduleIconName(key: string): IconName {
  return (MODULE_ICONS as Record<string, IconName>)[key] ?? "PuzzlePiece";
}

/** The admin page of a module, for the "Buka" link; modules without a page of their own have none. */
const MODULE_HREFS: Record<string, string> = {
  "fnb.tables": "/admin/meja",
  "fnb.kitchen": "/admin/dapur",
  "fnb.qr_order": "/admin/pesan-qr",
  "fnb.recipes": "/admin/bahan-baku",
  "inventory.purchasing": "/admin/pembelian",
  "finance.accounting": "/admin/akuntansi",
  "loyalty.promo": "/admin/loyalti",
  "crm.broadcast": "/admin/broadcast",
  "sales.online_orders": "/admin/pesanan-online",
  "sales.marketplace": "/admin/marketplace",
  "sales.storefront": "/admin/toko-online",
  "staff.attendance": "/admin/absensi",
  "staff.commission": "/admin/komisi",
  "retail.price_types": "/admin/tipe-harga",
  "retail.units": "/admin/satuan",
  "retail.imei": "/admin/nomor-seri",
  "retail.bundles": "/admin/paket",
  "payments.piti_own": "/admin/pembayaran/digital/piti-sendiri",
  "insights.daily_tally": "/admin",
};

export function moduleHref(key: string): string | null {
  return MODULE_HREFS[key] ?? null;
}
