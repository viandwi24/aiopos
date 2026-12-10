// Illustration keys of the quick-setup wizard. Source of truth: docs/design/illustrations.md (a test keeps both in step).
export type ArtShape = "h" | "s";
export type ArtFolder = "modules" | "types" | "steps" | "empty";

export interface ArtKey {
  /** Name of the image file without extension. */
  key: string;
  folder: ArtFolder;
  /** h = 16:9 wide, s = 1:1 square. */
  shape: ArtShape;
  /** Phosphor icon shown until the image exists. */
  icon: string;
}

export const ART_KEYS: readonly ArtKey[] = [
  { key: "module-fnb-tables", folder: "modules", shape: "h", icon: "Table" },
  { key: "module-fnb-kitchen", folder: "modules", shape: "h", icon: "CookingPot" },
  { key: "module-fnb-qr-order", folder: "modules", shape: "h", icon: "QrCode" },
  { key: "module-fnb-recipes", folder: "modules", shape: "h", icon: "Carrot" },
  { key: "module-inventory-purchasing", folder: "modules", shape: "h", icon: "ShoppingCart" },
  { key: "module-finance-accounting", folder: "modules", shape: "h", icon: "Books" },
  { key: "module-loyalty-promo", folder: "modules", shape: "h", icon: "Medal" },
  { key: "module-crm-broadcast", folder: "modules", shape: "h", icon: "Megaphone" },
  { key: "module-sales-online-orders", folder: "modules", shape: "h", icon: "Motorcycle" },
  { key: "module-sales-marketplace", folder: "modules", shape: "h", icon: "Storefront" },
  { key: "module-sales-storefront", folder: "modules", shape: "h", icon: "ShoppingBag" },
  { key: "module-staff-attendance", folder: "modules", shape: "h", icon: "CalendarCheck" },
  { key: "module-staff-commission", folder: "modules", shape: "h", icon: "HandCoins" },
  { key: "module-retail-price-types", folder: "modules", shape: "h", icon: "Tag" },
  { key: "module-retail-units", folder: "modules", shape: "h", icon: "Ruler" },
  { key: "module-retail-imei", folder: "modules", shape: "h", icon: "Barcode" },
  { key: "module-retail-bundles", folder: "modules", shape: "h", icon: "Package" },
  { key: "module-insights-daily-tally", folder: "modules", shape: "h", icon: "ChartBar" },
  { key: "module-generic", folder: "modules", shape: "h", icon: "PuzzlePiece" },
  { key: "type-warung-makan", folder: "types", shape: "s", icon: "BowlFood" },
  { key: "type-kafe", folder: "types", shape: "s", icon: "Coffee" },
  { key: "type-restoran", folder: "types", shape: "s", icon: "ForkKnife" },
  { key: "type-jajanan", folder: "types", shape: "s", icon: "IceCream" },
  { key: "type-kue-roti", folder: "types", shape: "s", icon: "Cake" },
  { key: "type-kelontong", folder: "types", shape: "s", icon: "Basket" },
  { key: "type-grosir", folder: "types", shape: "s", icon: "Package" },
  { key: "type-fashion", folder: "types", shape: "s", icon: "TShirt" },
  { key: "type-elektronik", folder: "types", shape: "s", icon: "DeviceMobile" },
  { key: "type-kecantikan", folder: "types", shape: "s", icon: "Sparkle" },
  { key: "type-toko-online", folder: "types", shape: "s", icon: "ShoppingBag" },
  { key: "type-salon", folder: "types", shape: "s", icon: "Scissors" },
  { key: "type-laundry", folder: "types", shape: "s", icon: "Drop" },
  { key: "type-bengkel", folder: "types", shape: "s", icon: "Wrench" },
  { key: "type-jasa-lain", folder: "types", shape: "s", icon: "Briefcase" },
  { key: "type-lainnya", folder: "types", shape: "s", icon: "DotsThreeOutline" },
  { key: "step-welcome", folder: "steps", shape: "h", icon: "Storefront" },
  { key: "step-type", folder: "steps", shape: "h", icon: "Storefront" },
  { key: "step-scale", folder: "steps", shape: "h", icon: "UsersThree" },
  { key: "step-selling", folder: "steps", shape: "h", icon: "ShoppingBag" },
  { key: "step-payments", folder: "steps", shape: "h", icon: "Wallet" },
  { key: "step-staff", folder: "steps", shape: "h", icon: "UsersThree" },
  { key: "step-modules", folder: "steps", shape: "h", icon: "PuzzlePiece" },
  { key: "step-summary", folder: "steps", shape: "h", icon: "ClipboardText" },
  { key: "step-done", folder: "steps", shape: "h", icon: "CheckCircle" },
  { key: "empty-products", folder: "empty", shape: "s", icon: "Package" },
  { key: "empty-tables", folder: "empty", shape: "s", icon: "Table" },
  { key: "empty-modules", folder: "empty", shape: "s", icon: "PuzzlePiece" },
  { key: "device-pair", folder: "empty", shape: "s", icon: "DeviceTablet" },
  { key: "setup-resume", folder: "empty", shape: "s", icon: "ClipboardText" },
];

const BY_KEY: Record<string, ArtKey> = Object.fromEntries(ART_KEYS.map((a) => [a.key, a]));

export const FALLBACK_ICON = "PuzzlePiece";

/** The entry of a key; undefined for a key the app does not know. */
export function artKey(key: string): ArtKey | undefined {
  return BY_KEY[key];
}

/** Art key of a module; a module without its own image uses module-generic. */
export function moduleArtKey(moduleKey: string): string {
  const k = `module-${moduleKey.replaceAll(".", "-").replaceAll("_", "-")}`;
  return BY_KEY[k] ? k : "module-generic";
}

/** Art key of a business type (snake_case subtype, e.g. warung_makan). */
export function typeArtKey(subtype: string): string {
  const k = `type-${subtype.replaceAll("_", "-")}`;
  return BY_KEY[k] ? k : "type-lainnya";
}

/** Image budget in bytes per shape (docs/design/illustrations.md section 1). */
export const ART_BUDGET_BYTES: Record<ArtShape, number> = { h: 70 * 1024, s: 35 * 1024 };
