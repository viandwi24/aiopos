// The transactions list (CORE-34): its filters, kept in the URL so a link (or the back button) shows the same
// list, and turned into the query of `GET /orders`. Totals are rupiah typed as text and parsed without floats.
import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { parseRupiah } from "../catalog/price.js";
import { daysBefore } from "../home/summary.js";
import { isDay } from "../time.js";

export type OrderSummary = Schemas["OrderSummary"];
export type OrderStatus = OrderSummary["status"];
export type SearchKind = "number" | "customer" | "total";

export const STATUSES: readonly OrderStatus[] = [
  "open",
  "paid",
  "partially_refunded",
  "refunded",
  "voided",
  "split",
];
export const SEARCH_KINDS: readonly SearchKind[] = ["number", "customer", "total"];

const f = messages.orders.filters;

export interface OrderFilter {
  from: string;
  to: string;
  outlet: string;
  device: string;
  shift: string;
  cashier: string;
  /** One customer's transactions (`customer_id`), from the customer page; every day unless dates are given. */
  customerId: string;
  status: OrderStatus | "";
  searchKind: SearchKind;
  search: string;
}

/** The last seven business days, everything else open. */
export function defaultFilter(today: string): OrderFilter {
  return {
    from: daysBefore(today, 6),
    to: today,
    outlet: "",
    device: "",
    shift: "",
    cashier: "",
    customerId: "",
    status: "",
    searchKind: "number",
    search: "",
  };
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function id(value: string | null): string {
  return value && UUID.test(value) ? value : "";
}

/**
 * The filter a URL asks for. Unknown or broken values fall back to the default. A link to one shift
 * (`?shift=`) without dates shows every day of that shift, since a shift can be older than a week.
 */
export function filterFromUrl(params: Pick<URLSearchParams, "get" | "has">, today: string): OrderFilter {
  const base = defaultFilter(today);
  const shift = id(params.get("shift"));
  const customerId = id(params.get("customer"));
  const allDays = shift !== "" || customerId !== "";
  const hasDates = params.has("from") || params.has("to");
  const from = params.get("from") ?? "";
  const to = params.get("to") ?? "";
  const status = params.get("status") ?? "";
  const kind = params.get("by") ?? "";
  return {
    from: hasDates ? (isDay(from) ? from : "") : allDays ? "" : base.from,
    to: hasDates ? (isDay(to) ? to : "") : allDays ? "" : base.to,
    outlet: id(params.get("outlet")),
    device: id(params.get("device")),
    shift,
    cashier: id(params.get("cashier")),
    customerId,
    status: (STATUSES as readonly string[]).includes(status) ? (status as OrderStatus) : "",
    searchKind: (SEARCH_KINDS as readonly string[]).includes(kind) ? (kind as SearchKind) : "number",
    search: (params.get("q") ?? "").slice(0, 80),
  };
}

/** The URL query of a filter; values equal to the default are left out, dates are kept once a shift is chosen. */
export function filterToUrl(filter: OrderFilter, today: string): string {
  const base = defaultFilter(today);
  const p = new URLSearchParams();
  // With a shift the default is "every day of it" (no dates); without one, the last seven days.
  const datesDefault =
    filter.shift || filter.customerId
      ? filter.from === "" && filter.to === ""
      : filter.from === base.from && filter.to === base.to;
  if (!datesDefault) {
    p.set("from", filter.from);
    p.set("to", filter.to);
  }
  if (filter.outlet) p.set("outlet", filter.outlet);
  if (filter.device) p.set("device", filter.device);
  if (filter.shift) p.set("shift", filter.shift);
  if (filter.cashier) p.set("cashier", filter.cashier);
  if (filter.customerId) p.set("customer", filter.customerId);
  if (filter.status) p.set("status", filter.status);
  if (filter.search.trim()) {
    p.set("by", filter.searchKind);
    p.set("q", filter.search.trim());
  }
  const text = p.toString();
  return text ? `?${text}` : "";
}

export type OrdersQuery = {
  from?: string;
  to?: string;
  outlet_id?: string;
  device_id?: string;
  shift_id?: string;
  created_by?: string;
  status?: OrderStatus;
  number?: string;
  customer?: string;
  customer_id?: string;
  total?: number;
};

/** The query of `GET /orders`, or the sentence that says what is wrong with the filter. */
export function toQuery(
  filter: OrderFilter,
): { ok: true; query: OrdersQuery } | { ok: false; error: string } {
  if ((filter.from && !isDay(filter.from)) || (filter.to && !isDay(filter.to)))
    return { ok: false, error: f.badDay };
  if (filter.from && filter.to && filter.from > filter.to) return { ok: false, error: f.badRange };
  const q: OrdersQuery = {};
  if (filter.from) q.from = filter.from;
  if (filter.to) q.to = filter.to;
  if (filter.outlet) q.outlet_id = filter.outlet;
  if (filter.device) q.device_id = filter.device;
  if (filter.shift) q.shift_id = filter.shift;
  if (filter.cashier) q.created_by = filter.cashier;
  if (filter.customerId) q.customer_id = filter.customerId;
  if (filter.status) q.status = filter.status;
  const search = filter.search.trim();
  if (search) {
    if (filter.searchKind === "total") {
      const total = parseRupiah(search);
      if (total === null) return { ok: false, error: f.badTotal };
      q.total = total;
    } else if (filter.searchKind === "number") {
      q.number = search.replace(/^#/, "").slice(0, 64);
    } else {
      q.customer = search.slice(0, 80);
    }
  }
  return { ok: true, query: q };
}

/** True when anything narrower than the default list is asked for. */
export function isFiltered(filter: OrderFilter, today: string): boolean {
  return filterToUrl(filter, today) !== "";
}

export type Tone = "success" | "info" | "warning" | "secondary" | "destructive";

export function statusTone(status: OrderStatus): Tone {
  switch (status) {
    case "paid":
      return "success";
    case "open":
      return "info";
    case "partially_refunded":
      return "warning";
    case "refunded":
      return "secondary";
    case "voided":
      return "destructive";
    case "split":
      return "secondary";
  }
}

export function orderProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    {},
    { forbidden: messages.orders.errors.forbidden, notFound: messages.orders.errors.notFound },
  );
}
