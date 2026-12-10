// Shifts and cash (CORE-25, CORE-27): filters of the list, how a variance reads, and the expected-cash
// breakdown. Expected cash and variance are the server's figures; when it sends null (no
// `shift.view_expected`) they are hidden, never worked out here.
import type { Schemas } from "@pos/contracts";
import { formatIDR } from "@pos/ui";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { daysBefore } from "../home/summary.js";
import { isDay } from "../time.js";

export type ShiftSummary = Schemas["ShiftSummary"];
export type ShiftDetail = Schemas["ShiftDetail"];
export type ShiftStatus = ShiftSummary["status"];

export const SHIFT_STATUSES: readonly ShiftStatus[] = ["open", "closed", "conflict"];

const m = messages.shifts;

export interface ShiftFilter {
  from: string;
  to: string;
  outlet: string;
  device: string;
  status: ShiftStatus | "";
}

export function defaultShiftFilter(today: string): ShiftFilter {
  return { from: daysBefore(today, 6), to: today, outlet: "", device: "", status: "" };
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function shiftFilterFromUrl(params: Pick<URLSearchParams, "get" | "has">, today: string): ShiftFilter {
  const base = defaultShiftFilter(today);
  const from = params.get("from");
  const to = params.get("to");
  const status = params.get("status") ?? "";
  const outlet = params.get("outlet") ?? "";
  const device = params.get("device") ?? "";
  return {
    from: from === null ? base.from : isDay(from) ? from : "",
    to: to === null ? base.to : isDay(to) ? to : "",
    outlet: UUID.test(outlet) ? outlet : "",
    device: UUID.test(device) ? device : "",
    status: (SHIFT_STATUSES as readonly string[]).includes(status) ? (status as ShiftStatus) : "",
  };
}

export function shiftFilterToUrl(filter: ShiftFilter, today: string): string {
  const base = defaultShiftFilter(today);
  const p = new URLSearchParams();
  if (filter.from !== base.from || filter.to !== base.to) {
    p.set("from", filter.from);
    p.set("to", filter.to);
  }
  if (filter.outlet) p.set("outlet", filter.outlet);
  if (filter.device) p.set("device", filter.device);
  if (filter.status) p.set("status", filter.status);
  const text = p.toString();
  return text ? `?${text}` : "";
}

export type ShiftsQuery = {
  from?: string;
  to?: string;
  outlet_id?: string;
  device_id?: string;
  status?: ShiftStatus;
};

export function shiftQuery(
  filter: ShiftFilter,
): { ok: true; query: ShiftsQuery } | { ok: false; error: string } {
  if (filter.from && filter.to && filter.from > filter.to) return { ok: false, error: m.filters.badRange };
  const q: ShiftsQuery = {};
  if (filter.from) q.from = filter.from;
  if (filter.to) q.to = filter.to;
  if (filter.outlet) q.outlet_id = filter.outlet;
  if (filter.device) q.device_id = filter.device;
  if (filter.status) q.status = filter.status;
  return { ok: true, query: q };
}

export type VarianceTone = "success" | "warning" | "destructive" | "hidden";

export interface VarianceView {
  tone: VarianceTone;
  /** "Pas", "Lebih", "Kurang"; empty when hidden. */
  label: string;
  /** "+Rp5.000", "−Rp12.000", "Rp0"; empty when hidden. */
  amount: string;
}

/**
 * How a variance reads. Null means the server did not send it (no permission, or the shift is still open):
 * nothing is shown. Short of cash is red, over is amber, exact is green, always with a word (DESIGN 1.4).
 */
export function varianceView(variance: number | null | undefined): VarianceView {
  if (variance === null || variance === undefined) return { tone: "hidden", label: "", amount: "" };
  if (variance === 0) return { tone: "success", label: m.variance.zero, amount: formatIDR(0) };
  if (variance > 0) return { tone: "warning", label: m.variance.over, amount: `+${formatIDR(variance)}` };
  return { tone: "destructive", label: m.variance.short, amount: formatIDR(variance) };
}

export function statusVariant(status: ShiftStatus): "success" | "secondary" | "warning" {
  return status === "open" ? "success" : status === "conflict" ? "warning" : "secondary";
}

export interface BreakdownRow {
  id: string;
  label: string;
  amount: number;
  sign: "+" | "−" | "";
}

/** The parts of expected cash in the order of CORE-25 rule 5; null when the server hid them. */
export function breakdownRows(detail: Pick<ShiftDetail, "breakdown">): BreakdownRow[] | null {
  const b = detail.breakdown;
  if (!b) return null;
  const c = m.detail.cash;
  return [
    { id: "opening", label: c.opening, amount: b.opening_cash, sign: "" },
    { id: "cash_sales", label: c.cashSales, amount: b.cash_sales, sign: "+" },
    { id: "receivable", label: c.receivable, amount: b.receivable_cash, sign: "+" },
    { id: "pay_in", label: c.payIn, amount: b.pay_in, sign: "+" },
    { id: "pay_out", label: c.payOut, amount: b.pay_out, sign: "−" },
    { id: "refunds", label: c.refunds, amount: b.refunds_cash, sign: "−" },
  ];
}

/** Shifts whose stored variance is not zero (for the owner's alerts); hidden variances never count. */
export function withVariance(shifts: readonly ShiftSummary[]): ShiftSummary[] {
  return shifts.filter((s) => typeof s.variance === "number" && s.variance !== 0);
}

export function shiftProblemText(problem: ApiProblem): string {
  return problemSentence(problem, {}, { forbidden: m.errors.forbidden, notFound: m.errors.notFound });
}
