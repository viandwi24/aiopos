// The five report pages under /admin/laporan and the export each one offers.
import { messages } from "#lib";
import type { ReportKey } from "./filters.js";

const t = messages.reports.tabs;

export interface ReportTab {
  id: keyof typeof t;
  href: string;
  label: string;
  report: ReportKey;
  /** False for a view the export does not cover (the outlet comparison). */
  exportable: boolean;
  /** Only with two or more outlets in scope: a single-outlet business sees five tabs, not six. */
  multiOutlet?: boolean;
}

export const BASE = "/admin/laporan";

export const TABS: readonly ReportTab[] = [
  { id: "summary", href: BASE, label: t.summary, report: "sales-summary", exportable: true },
  { id: "products", href: `${BASE}/produk`, label: t.products, report: "sales-by-product", exportable: true },
  {
    id: "payments",
    href: `${BASE}/metode-bayar`,
    label: t.payments,
    report: "payment-methods",
    exportable: true,
  },
  // The MDR estimate has no export yet (PAR-23): the buttons stay off on this tab.
  { id: "mdr", href: `${BASE}/mdr`, label: t.mdr, report: "payment-methods", exportable: false },
  { id: "shifts", href: `${BASE}/shift-kasir`, label: t.shifts, report: "shifts-cashiers", exportable: true },
  {
    id: "receivables",
    href: `${BASE}/kasbon`,
    label: t.receivables,
    report: "receivables",
    exportable: true,
  },
  {
    id: "customers",
    href: `${BASE}/pelanggan`,
    label: t.customers,
    report: "customers",
    exportable: true,
  },
  {
    id: "categories",
    href: `${BASE}/kategori`,
    label: t.categories,
    report: "sales-by-category",
    exportable: true,
  },
  {
    id: "voidsRefunds",
    href: `${BASE}/refund-batal`,
    label: t.voidsRefunds,
    report: "refunds-voids",
    exportable: true,
  },
  {
    id: "visitors",
    href: `${BASE}/pengunjung`,
    label: t.visitors,
    report: "visitors",
    exportable: true,
  },
  {
    id: "profitLoss",
    href: `${BASE}/laba-rugi`,
    label: t.profitLoss,
    report: "profit-loss",
    exportable: true,
  },
  {
    id: "stockValue",
    href: `${BASE}/nilai-stok`,
    label: t.stockValue,
    report: "stock-value",
    exportable: true,
  },
  {
    // Both need the module Loyalti dan promo; with it off the page says so (409 module_not_active).
    id: "loyaltyPoints",
    href: `${BASE}/poin`,
    label: t.loyaltyPoints,
    report: "loyalty-points",
    exportable: true,
  },
  {
    id: "promoUsage",
    href: `${BASE}/promo`,
    label: t.promoUsage,
    report: "promo-usage",
    exportable: true,
  },
  { id: "taxes", href: `${BASE}/pajak`, label: t.taxes, report: "taxes", exportable: true },
  { id: "fees", href: `${BASE}/biaya`, label: t.fees, report: "fees", exportable: true },
  {
    // The finance book is its own page (PAR-03); it sits among the reports so the menu gains no entry.
    id: "finance",
    href: "/admin/keuangan",
    label: t.finance,
    report: "profit-loss",
    exportable: false,
  },
  {
    id: "outlets",
    href: `${BASE}/outlet`,
    label: t.outlets,
    report: "sales-summary",
    exportable: false,
    multiOutlet: true,
  },
];

/** The tabs a business sees: the outlet comparison only when there is more than one outlet to compare. */
export function visibleTabs(outletCount: number): readonly ReportTab[] {
  return TABS.filter((tab) => !tab.multiOutlet || outletCount > 1);
}

/** The tab of a path (a trailing slash is the same page); unknown paths fall back to the summary. */
export function tabAt(pathname: string): ReportTab {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  return TABS.find((tab) => tab.href === path) ?? (TABS[0] as ReportTab);
}
