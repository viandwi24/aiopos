// The admin navigation: groups of entries, which permission shows which, and which one is "here". Entries whose
// screen does not exist yet are kept (so the menu does not shift when they land) but drawn as "Segera"
// without a link. An entry is shown when the member holds one of its permissions (the effective list of
// `GET /auth/session`, so a permission the owner added or removed counts). Hiding an entry is not a permission
// check: the server refuses what a member may not do.
import { messages } from "#lib";
import { grants, type MemberAccess, type Permission } from "../auth/permissions.js";

const n = messages.shell.nav;

export type NavIcon =
  | "home"
  | "receipt"
  | "chart"
  | "products"
  | "stock"
  | "customers"
  | "cash"
  | "staff"
  | "devices"
  | "modules"
  | "tables"
  | "qrOrder"
  | "recipes"
  | "purchasing"
  | "kitchen"
  | "attendance"
  | "commission"
  | "accounting"
  | "loyalty"
  | "priceTypes"
  | "units"
  | "imei"
  | "bundles"
  | "online"
  | "broadcast"
  | "marketplace"
  | "storefront"
  | "settings"
  | "payments"
  | "digitalPayments"
  | "reconcile"
  | "billing"
  | "audit"
  | "data"
  | "integrations"
  | "syncReview"
  | "reviews"
  | "more";

export interface NavItem {
  /** Stable id, also used for tests. */
  id: string;
  label: string;
  icon: NavIcon;
  /** Null while the screen does not exist yet ("Segera"). */
  href: string | null;
  /** Permissions that show the entry (any one); empty = every member. Mirrors the route policy of its first read. */
  anyOf: readonly Permission[];
  /** A module key: the entry shows only while that module is on for the business (modules are off by default). */
  module?: string;
  /** The "Lainnya" entry itself: drawn only while the member may open at least one of the entries of the `overflow` group. */
  isMore?: boolean;
}

export interface NavGroup {
  id: string;
  label: string;
  items: NavItem[];
  /**
   * Rarely used entries (reconciliation, audit log, keys...). They are not drawn in the menu: they are listed on the
   * "Lainnya" page (`moreFor`), and stay here so the top bar still knows which page is shown and who may see it.
   */
  overflow?: boolean;
}

// Transactions and shifts: report.view_own_shift sees them too, narrowed by the server to the own shifts.
const reviewers: readonly Permission[] = ["report.view", "report.view_own_shift"];

// The owner of a business with every module off sees 12 entries: 3 + 4 + 5 (docs/qa/review-ux-flow.md P1-3).
export const NAV: readonly NavGroup[] = [
  {
    id: "main",
    label: n.groups.main,
    items: [
      { id: "home", label: n.home, icon: "home", href: "/admin", anyOf: [] },
      { id: "orders", label: n.orders, icon: "receipt", href: "/admin/transaksi", anyOf: reviewers },
      { id: "reports", label: n.reports, icon: "chart", href: "/admin/laporan", anyOf: ["report.view"] },
    ],
  },
  {
    id: "sell",
    label: n.groups.sell,
    items: [
      {
        id: "products",
        label: n.products,
        icon: "products",
        href: "/admin/produk",
        anyOf: ["catalog.manage"],
      },
      // CORE-28/29: stock.adjust (supervisors by default, opname at their outlet) or report.view.
      {
        id: "stock",
        label: n.stock,
        icon: "stock",
        href: "/admin/stok",
        anyOf: ["stock.adjust", "report.view"],
      },
      {
        id: "customers",
        label: n.customers,
        icon: "customers",
        href: "/admin/pelanggan",
        anyOf: ["customer.manage", "report.view"],
      },
      { id: "cash", label: n.cash, icon: "cash", href: "/admin/shift", anyOf: reviewers },
    ],
  },
  // Every entry here belongs to a module and shows only while that module is on; with none on, the group is gone.
  {
    id: "extra",
    label: n.groups.extra,
    items: [
      // MOD-01: reading the floor needs tables.manage.
      {
        id: "tables",
        label: n.tables,
        icon: "tables",
        href: "/admin/meja",
        anyOf: ["tables.manage"],
        module: "fnb.tables",
      },
      // MOD-04.
      {
        id: "qrOrder",
        label: n.qrOrder,
        icon: "qrOrder",
        href: "/admin/pesan-qr",
        anyOf: ["qrorder.manage"],
        module: "fnb.qr_order",
      },
      // MOD-03: reading needs recipes.manage or stock.adjust.
      {
        id: "ingredients",
        label: n.ingredients,
        icon: "recipes",
        href: "/admin/bahan-baku",
        anyOf: ["recipes.manage", "stock.adjust"],
        module: "fnb.recipes",
      },
      // MOD-07.
      {
        id: "purchasing",
        label: n.purchasing,
        icon: "purchasing",
        href: "/admin/pembelian",
        anyOf: ["purchasing.manage"],
        module: "inventory.purchasing",
      },
      // MOD-02.
      {
        id: "kitchen",
        label: n.kitchen,
        icon: "kitchen",
        href: "/admin/dapur",
        anyOf: ["kitchen.manage"],
        module: "fnb.kitchen",
      },
      // MOD-08.
      {
        id: "attendance",
        label: n.attendance,
        icon: "attendance",
        href: "/admin/absensi",
        anyOf: ["attendance.manage"],
        module: "staff.attendance",
      },
      // PAR-09.
      {
        id: "commission",
        label: n.commission,
        icon: "commission",
        href: "/admin/komisi",
        anyOf: ["commission.manage"],
        module: "staff.commission",
      },
      // MOD-09.
      {
        id: "accounting",
        label: n.accounting,
        icon: "accounting",
        href: "/admin/akuntansi",
        anyOf: ["accounting.view"],
        module: "finance.accounting",
      },
      // MOD-06.
      {
        id: "online",
        label: n.online,
        icon: "online",
        href: "/admin/pesanan-online",
        anyOf: ["online.manage"],
        module: "sales.online_orders",
      },
      // MOD-05.
      {
        id: "loyalty",
        label: n.loyalty,
        icon: "loyalty",
        href: "/admin/loyalti",
        anyOf: ["loyalty.manage"],
        module: "loyalty.promo",
      },
      // PAR-07.
      {
        id: "priceTypes",
        label: n.priceTypes,
        icon: "priceTypes",
        href: "/admin/tipe-harga",
        anyOf: ["catalog.manage"],
        module: "retail.price_types",
      },
      // PAR-06.
      {
        id: "units",
        label: n.units,
        icon: "units",
        href: "/admin/satuan",
        anyOf: ["catalog.manage"],
        module: "retail.units",
      },
      // PAR-17.
      {
        id: "bundles",
        label: n.bundles,
        icon: "bundles",
        href: "/admin/paket",
        anyOf: ["catalog.manage"],
        module: "retail.bundles",
      },
      // PAR-20.
      {
        id: "imei",
        label: n.imei,
        icon: "imei",
        href: "/admin/nomor-seri",
        anyOf: ["imei.manage"],
        module: "retail.imei",
      },
      // MOD-10.
      {
        id: "broadcast",
        label: n.broadcast,
        icon: "broadcast",
        href: "/admin/broadcast",
        anyOf: ["broadcast.manage"],
        module: "crm.broadcast",
      },
      // MOD-11.
      {
        id: "marketplace",
        label: n.marketplace,
        icon: "marketplace",
        href: "/admin/marketplace",
        anyOf: ["marketplace.manage"],
        module: "sales.marketplace",
      },
      // PAR-18.
      {
        id: "storefront",
        label: n.storefront,
        icon: "storefront",
        href: "/admin/toko-online",
        anyOf: ["storefront.manage"],
        module: "sales.storefront",
      },
    ],
  },
  {
    id: "business",
    label: n.groups.business,
    items: [
      { id: "staff", label: n.staff, icon: "staff", href: "/admin/staf", anyOf: ["staff.manage"] },
      {
        id: "devices",
        label: n.devices,
        icon: "devices",
        href: "/admin/perangkat",
        anyOf: ["device.manage"],
      },
      { id: "modules", label: n.modules, icon: "modules", href: "/admin/modul", anyOf: ["module.manage"] },
      {
        id: "settings",
        label: n.settings,
        icon: "settings",
        href: "/admin/pengaturan",
        // A manager reaches only the Diskon tab (discount.manage); the rest of the page is owner-only.
        anyOf: ["settings.manage", "discount.manage"],
      },
      // The one entry for everything in the `more` group below.
      { id: "more", label: n.more, icon: "more", href: "/admin/lainnya", anyOf: [], isMore: true },
    ],
  },
  {
    id: "more",
    label: n.groups.more,
    overflow: true,
    items: [
      // Billing: plan, usage against limits, trials, invoices (the owner).
      {
        id: "billing",
        label: n.billing,
        icon: "billing",
        href: "/admin/langganan",
        anyOf: ["billing.manage"],
      },
      // US-143: rejected and flagged sync data of every tablet (device.manage, like held mutations).
      {
        id: "sync-review",
        label: n.syncReview,
        icon: "syncReview",
        href: "/admin/sinkron",
        anyOf: ["device.manage"],
      },
      // CORE-17, US-064: QRIS intents and payments without a sale (report.view reads; settling is settings.manage).
      {
        id: "payments",
        label: n.payments,
        icon: "payments",
        href: "/admin/pembayaran",
        anyOf: ["report.view"],
      },
      // CORE-38: turn on QRIS through Piti (sub-merchant onboarding), choose the route, own Piti keys (the owner).
      {
        id: "digital-payments",
        label: n.digitalPayments,
        icon: "digitalPayments",
        href: "/admin/pembayaran/digital",
        anyOf: ["settings.manage"],
      },
      // PKG-03: reconciliation with provider settlement, settlement report, import and provider routes.
      {
        id: "reconcile",
        label: n.reconcile,
        icon: "reconcile",
        href: "/admin/rekonsiliasi",
        anyOf: ["report.view"],
      },
      // CORE-35: owner and manager (audit.view). CORE-36 and US-152: the owner.
      { id: "audit", label: n.audit, icon: "audit", href: "/admin/audit", anyOf: ["audit.view"] },
      {
        id: "data",
        label: n.data,
        icon: "data",
        href: "/admin/pengaturan/data",
        anyOf: ["data.export", "settings.manage"],
      },
      // Public API: keys and webhooks (integration.manage, the owner; docs/specs/public-api.md).
      {
        id: "integrations",
        label: n.integrations,
        icon: "integrations",
        href: "/admin/pengaturan/integrasi",
        anyOf: ["integration.manage"],
      },
      // PAR-10: reviews left on digital receipts (report.view reads; hiding is review.manage).
      {
        id: "reviews",
        label: n.reviews,
        icon: "reviews",
        href: "/admin/ulasan",
        anyOf: ["report.view"],
      },
    ],
  },
];

function visible(item: NavItem, access: MemberAccess, activeModules: ReadonlySet<string>): boolean {
  return (
    (item.module === undefined || activeModules.has(item.module)) &&
    (item.anyOf.length === 0 || grants(access, item.anyOf))
  );
}

/** The rarely used entries this member may open: the content of the "Lainnya" page. */
export function moreFor(
  access: MemberAccess | null | undefined,
  groups: readonly NavGroup[] = NAV,
  activeModules: ReadonlySet<string> = new Set(),
): NavItem[] {
  if (!access) return [];
  return groups
    .filter((g) => g.overflow)
    .flatMap((g) => g.items.filter((i) => visible(i, access, activeModules)));
}

/**
 * The groups a member sees in the menu; a group left with no entry is dropped, and so are the `overflow` groups (they
 * live behind "Lainnya", which is drawn only when the member may open one of them). No business chosen: nothing.
 */
export function navFor(
  access: MemberAccess | null | undefined,
  groups: readonly NavGroup[] = NAV,
  activeModules: ReadonlySet<string> = new Set(),
): NavGroup[] {
  if (!access) return [];
  const hasMore = moreFor(access, groups, activeModules).length > 0;
  return groups
    .filter((g) => !g.overflow)
    .map((g) => ({
      ...g,
      items: g.items.filter((item) => (item.isMore ? hasMore : visible(item, access, activeModules))),
    }))
    .filter((g) => g.items.length > 0);
}

/** True when `href` is the page shown. `/admin` is only itself; other entries also own their sub-pages. */
export function isHere(href: string | null, pathname: string, groups: readonly NavGroup[] = NAV): boolean {
  if (!covers(href, pathname)) return false;
  // A deeper entry owns its own pages: "/admin/pengaturan/data" is not also "/admin/pengaturan".
  for (const g of groups)
    for (const item of g.items)
      if (item.href !== null && item.href.length > (href ?? "").length && covers(item.href, pathname))
        return false;
  return true;
}

function covers(href: string | null, pathname: string): boolean {
  if (href === null) return false;
  if (href === "/admin") return pathname === "/admin" || pathname === "/admin/";
  return pathname === href || pathname.startsWith(`${href}/`);
}

/** The entry of the page shown, for the page title and breadcrumb in the top bar. */
export function currentItem(pathname: string, groups: readonly NavGroup[] = NAV): NavItem | null {
  for (const g of groups) for (const item of g.items) if (isHere(item.href, pathname, groups)) return item;
  return null;
}

/** One or two capital letters for an avatar: "Kopi Senja" → "KS", "warung" → "W". */
export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  const letters = words.slice(0, 2).map((w) => [...w][0] ?? "");
  return letters.join("").toUpperCase();
}
