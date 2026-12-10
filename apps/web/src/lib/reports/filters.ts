// The reports filter (CORE-31): a date range in business-local days, picked from a preset or typed, and an
// outlet. It lives in the URL so a link (or the back button) shows the same report, and becomes the query
// every report endpoint takes. The server checks the same rules; these only say what is wrong sooner.
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { daysBefore } from "../home/summary.js";
import { isDay } from "../time.js";

export const PRESETS = ["today", "yesterday", "7d", "month", "custom"] as const;
export type Preset = (typeof PRESETS)[number];

/** The longest range one report covers, both ends counted (`reports/api.MaxRangeDays`). */
export const MAX_RANGE_DAYS = 366;

/** The reports with an export (`GET /reports/{report}/export`). */
export const REPORTS = [
  "sales-summary",
  "sales-by-product",
  "payment-methods",
  "shifts-cashiers",
  "receivables",
  "customers",
  "sales-by-category",
  "refunds-voids",
  "visitors",
  "profit-loss",
  "stock-value",
  "loyalty-points",
  "promo-usage",
  "taxes",
  "fees",
] as const;
export type ReportKey = (typeof REPORTS)[number];
export type ExportFormat = "xlsx" | "csv";

export interface ReportFilter {
  preset: Preset;
  from: string;
  to: string;
  outlet: string;
}

export interface ReportQuery {
  from: string;
  to: string;
  outlet_id?: string;
  /** Sales summary only (PAR-23): "cash" takes kasbon out and adds settlements. */
  basis?: "accrual" | "cash";
}

export const DEFAULT_PRESET: Preset = "7d";

const f = messages.reports.filter;
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** The first day of the month of `day` (`YYYY-MM-DD`). */
export function monthStart(day: string): string {
  return `${day.slice(0, 8)}01`;
}

/** Days from `from` to `to`, both counted: the same day is 1. Negative when `from` is after `to`. */
export function daySpan(from: string, to: string): number {
  const a = Date.parse(`${from}T00:00:00Z`);
  const b = Date.parse(`${to}T00:00:00Z`);
  return Math.round((b - a) / 86_400_000) + 1;
}

/** The days a preset covers, counted from the business-local `today`. Custom keeps what was typed. */
export function rangeOf(
  preset: Preset,
  today: string,
  typed?: { from: string; to: string },
): { from: string; to: string } {
  switch (preset) {
    case "today":
      return { from: today, to: today };
    case "yesterday": {
      const day = daysBefore(today, 1);
      return { from: day, to: day };
    }
    case "7d":
      return { from: daysBefore(today, 6), to: today };
    case "month":
      return { from: monthStart(today), to: today };
    case "custom":
      return typed ?? { from: daysBefore(today, 6), to: today };
  }
}

/** A filter for a preset, keeping the outlet. */
export function withPreset(filter: ReportFilter, preset: Preset, today: string): ReportFilter {
  const range = rangeOf(preset, today, { from: filter.from, to: filter.to });
  return { ...filter, preset, ...range };
}

export function defaultFilter(today: string): ReportFilter {
  return { preset: DEFAULT_PRESET, ...rangeOf(DEFAULT_PRESET, today), outlet: "" };
}

/**
 * The filter a URL asks for: `?range=today|yesterday|7d|month`, or `?from=&to=` for chosen days, and `?outlet=`.
 * Unknown values fall back to the default; typed days are kept even when broken so the screen can say why.
 */
export function filterFromUrl(params: Pick<URLSearchParams, "get">, today: string): ReportFilter {
  const outlet = params.get("outlet") ?? "";
  const base = { outlet: UUID.test(outlet) ? outlet : "" };
  const from = params.get("from");
  const to = params.get("to");
  if (from !== null || to !== null) return { ...base, preset: "custom", from: from ?? "", to: to ?? "" };
  const range = params.get("range") ?? "";
  const preset =
    (PRESETS as readonly string[]).includes(range) && range !== "custom" ? (range as Preset) : DEFAULT_PRESET;
  return { ...base, preset, ...rangeOf(preset, today) };
}

/** The URL query of a filter (with `?`), or "" for the default. */
export function filterToUrl(filter: ReportFilter): string {
  const p = new URLSearchParams();
  if (filter.preset === "custom") {
    p.set("from", filter.from);
    p.set("to", filter.to);
  } else if (filter.preset !== DEFAULT_PRESET) {
    p.set("range", filter.preset);
  }
  if (filter.outlet) p.set("outlet", filter.outlet);
  const text = p.toString();
  return text ? `?${text}` : "";
}

/** The query of the report endpoints, or the sentence that says what is wrong with the range. */
export function toQuery(
  filter: ReportFilter,
): { ok: true; query: ReportQuery } | { ok: false; error: string } {
  if (!isDay(filter.from) || !isDay(filter.to)) return { ok: false, error: f.badDate };
  const span = daySpan(filter.from, filter.to);
  if (span < 1) return { ok: false, error: f.fromAfterTo };
  if (span > MAX_RANGE_DAYS) return { ok: false, error: fill(f.tooLong, { max: MAX_RANGE_DAYS }) };
  return {
    ok: true,
    query: { from: filter.from, to: filter.to, ...(filter.outlet ? { outlet_id: filter.outlet } : {}) },
  };
}

/**
 * The file name in a `Content-Disposition` answer (`attachment; filename="laporan-....csv"`, or the RFC 5987
 * `filename*=UTF-8''...` form). Null when the header is missing, or the browser could not read it (the API must
 * list it in `Access-Control-Expose-Headers`). Path parts are dropped so a name can never point elsewhere.
 */
export function filenameFromDisposition(header: string | null): string | null {
  if (!header) return null;
  const star = /filename\*\s*=\s*(?:UTF-8|utf-8)''([^;]+)/.exec(header);
  let name: string | null = null;
  if (star?.[1]) {
    try {
      name = decodeURIComponent(star[1].trim());
    } catch {
      name = null;
    }
  }
  if (name === null) {
    const plain = /filename\s*=\s*(?:"([^"]*)"|([^;]+))/.exec(header);
    name = (plain?.[1] ?? plain?.[2] ?? "").trim();
  }
  const base = name.split(/[\\/]/).pop()?.trim() ?? "";
  return base === "" || base === "." || base === ".." ? null : base;
}

/** The file name the server gives an export (`laporan-{report}-{from}-{to}.{format}`); used when the header is unreadable. */
export function exportName(report: ReportKey, query: ReportQuery, format: ExportFormat): string {
  return `laporan-${report}-${query.from}-${query.to}.${format}`;
}
