import { formatIDR } from "@pos/ui";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import type { BusinessModule, DailyTally, HourSales } from "./api.js";

const m = messages.platform;

/** Module keys that run: on trial or active. The server already reports an ended trial as disabled. */
export function activeKeys(items: readonly BusinessModule[]): string[] {
  return items.filter((item) => item.status !== "disabled").map((item) => item.key);
}

type Known = Record<string, { name: string; about: string }>;

/** Name and one line about a module; a key the app does not know shows the name the server gave, else the key. */
export function moduleInfo(key: string, serverName?: string): { name: string; about: string } {
  const known = (m.modules.known as Known)[key];
  return known ?? { name: serverName && serverName !== "" ? serverName : key, about: "" };
}

/** Modules that are demos, not features to run a shop with: shown last and marked "Contoh". */
const EXAMPLE_KEYS: readonly string[] = ["insights.daily_tally", "example.note"];

export function isExample(key: string): boolean {
  return EXAMPLE_KEYS.includes(key);
}

export type ModuleGroupId = "fnb" | "stock" | "customers" | "online" | "team" | "example" | "other";

/** Which heading a module sits under on the Modul page; a key the app does not know goes to "Lainnya". */
const GROUP_OF: Record<string, ModuleGroupId> = {
  "fnb.tables": "fnb",
  "fnb.qr_order": "fnb",
  "fnb.kitchen": "fnb",
  "fnb.recipes": "fnb",
  "inventory.purchasing": "stock",
  "finance.accounting": "stock",
  "loyalty.promo": "customers",
  "crm.broadcast": "customers",
  "retail.price_types": "customers",
  "retail.units": "stock",
  "retail.imei": "stock",
  "retail.bundles": "stock",
  "sales.online_orders": "online",
  "sales.marketplace": "online",
  "staff.attendance": "team",
};

export interface ModuleGroup<T extends { key: string }> {
  id: ModuleGroupId;
  title: string;
  items: T[];
}

/**
 * The modules under their category headings, in a fixed order. A food and drink business sees "Restoran dan kafe"
 * first; every other type sees it after the groups that fit any shop. Empty groups are left out and demos come last.
 */
export function groupModules<T extends { key: string }>(
  items: readonly T[],
  businessType?: string,
): ModuleGroup<T>[] {
  const order: ModuleGroupId[] = ["stock", "customers", "online", "team", "other", "example"];
  order.splice(businessType === "fnb" ? 0 : order.indexOf("other"), 0, "fnb");
  const titles = m.modules.groups;
  return order
    .map((id) => ({
      id,
      title: titles[id],
      items: items.filter((i) => (isExample(i.key) ? "example" : (GROUP_OF[i.key] ?? "other")) === id),
    }))
    .filter((g) => g.items.length > 0);
}

function dayText(iso: string, timeZone: string): string {
  return new Date(iso).toLocaleDateString("id-ID", {
    day: "numeric",
    month: "long",
    year: "numeric",
    timeZone,
  });
}

/** "Uji coba sampai 20 Desember 2026" for a trial, nothing for the others. */
export function trialText(item: BusinessModule, timeZone = "Asia/Jakarta"): string | null {
  if (item.status !== "trial" || item.trial_ends_at === null) return null;
  return fill(m.modules.trialUntil, { date: dayText(item.trial_ends_at, timeZone) });
}

/** "Rabu, 9 Desember 2026" for a `YYYY-MM-DD` day (a day has no zone, so it is read at UTC noon on purpose). */
export function dateText(date: string): string {
  const at = new Date(`${date}T12:00:00Z`);
  if (Number.isNaN(at.getTime())) return date;
  return at.toLocaleDateString("id-ID", {
    weekday: "long",
    day: "numeric",
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  });
}

/** "Dihitung sejak modul aktif 8 Desember 2026." in the zone of the business, or null when the server gave no date. */
export function sinceText(tally: DailyTally): string | null {
  if (tally.counting_since === null) return null;
  return fill(m.tally.since, { date: dayText(tally.counting_since, tally.timezone) });
}

export function hourLabel(hour: number): string {
  const from = String(hour).padStart(2, "0");
  return `${from}.00–${String((hour + 1) % 24).padStart(2, "0")}.00`;
}

export interface HourBar {
  hour: number;
  label: string;
  /** Share of the busiest hour, 0 to 100, for the bar. */
  percent: number;
  text: string;
}

/**
 * One bar per hour from the first to the last hour with sales (the server sends all 24 hours, quiet ones as zero), so
 * a quiet hour in between is shown as an empty bar and the day reads as a timeline. The bar is the revenue of the hour against the busiest hour.
 */
export function hourBars(all: readonly HourSales[]): HourBar[] {
  const hours = all.filter((h) => h.order_count > 0);
  if (hours.length === 0) return [];
  const byHour = new Map(hours.map((h) => [h.hour, h]));
  const first = Math.min(...hours.map((h) => h.hour));
  const last = Math.max(...hours.map((h) => h.hour));
  const top = Math.max(...hours.map((h) => h.revenue));
  const bars: HourBar[] = [];
  for (let hour = first; hour <= last; hour += 1) {
    const sales = byHour.get(hour) ?? { hour, order_count: 0, revenue: 0 };
    bars.push({
      hour,
      label: hourLabel(hour),
      percent: top === 0 ? 0 : Math.round((sales.revenue / top) * 100),
      text: fill(m.tally.hourRow, {
        hour: hourLabel(hour),
        count: sales.order_count,
        revenue: formatIDR(sales.revenue),
      }),
    });
  }
  return bars;
}
