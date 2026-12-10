// The per-day series of the sales summary (`SalesSummary.series`) laid out for an inline SVG line, and the sentence
// for a hidden gross profit (`gross_profit_hidden_reason`). Pure; the figures are the server's.
import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";

export type SalesDay = Schemas["SalesDay"];
export type ProfitHiddenReason = NonNullable<Schemas["SalesSummary"]["gross_profit_hidden_reason"]>;

export interface TrendPoint {
  date: string;
  value: number;
  orders: number;
  x: number;
  y: number;
}

export interface Trend {
  points: TrendPoint[];
  /** SVG path of the line, "" with fewer than two days. */
  line: string;
  /** Height of the zero line (net sales can go below zero on a refund day). */
  zeroY: number;
  max: number;
  min: number;
}

/** Points in a `width` x `height` box: x by day, y scaled between the lowest (or 0) and highest net sales. */
export function trendOf(series: readonly SalesDay[], width: number, height: number): Trend {
  const values = series.map((d) => d.net_sales);
  const max = Math.max(0, ...values);
  const min = Math.min(0, ...values);
  const span = max - min || 1;
  const step = series.length > 1 ? width / (series.length - 1) : 0;
  const yOf = (v: number) => Math.round(((max - v) / span) * height * 100) / 100;
  const points = series.map((d, i) => ({
    date: d.date,
    value: d.net_sales,
    orders: d.orders,
    x: series.length > 1 ? Math.round(i * step * 100) / 100 : width / 2,
    y: yOf(d.net_sales),
  }));
  const line = points.length > 1 ? points.map((p, i) => `${i === 0 ? "M" : "L"}${p.x} ${p.y}`).join(" ") : "";
  return { points, line, zeroY: yOf(0), max, min };
}

/** Why the gross profit is "—", in words; the general sentence for an older server without a reason. */
export function profitHiddenText(reason: ProfitHiddenReason | null | undefined): string {
  const t = messages.reports.profitHidden;
  if (reason === "permission") return t.permission;
  if (reason === "missing_cost") return t.missingCost;
  return messages.reports.hiddenProfit;
}
