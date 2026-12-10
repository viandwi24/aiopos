// Rules of "Perlu ditinjau" (US-143) that do not need a browser: the filter in the URL sense, the sentence for a
// code, the lines of a summary and where an item links to. The page only draws what these return.
import { formatIDR } from "@pos/ui";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";
import { methodName, type PaymentMethodName } from "../payment-methods/rules.js";
import { dateTimeIn, isDay } from "../time.js";
import type { ReviewQuery, SyncReview } from "./api.js";

const m = messages.syncReview;

export type StatusFilter = "open" | "resolved" | "all";
export type ResultFilter = "" | "rejected" | "needs_review";

export interface ReviewFilter {
  status: StatusFilter;
  result: ResultFilter;
  code: string;
  outlet: string;
  from: string;
  to: string;
}

export const MAX_NOTE = 500;

/** Open items of every day: what the owner came for. */
export function defaultReviewFilter(): ReviewFilter {
  return { status: "open", result: "", code: "", outlet: "", from: "", to: "" };
}

export function isReviewFiltered(f: ReviewFilter): boolean {
  const d = defaultReviewFilter();
  return (Object.keys(d) as (keyof ReviewFilter)[]).some((k) => f[k] !== d[k]);
}

/** The query for the server, or the sentence that says why the filter cannot be sent. */
export function reviewQuery(
  f: ReviewFilter,
): { ok: true; query: ReviewQuery } | { ok: false; error: string } {
  if (f.from && f.to && isDay(f.from) && isDay(f.to) && f.to < f.from)
    return { ok: false, error: m.filters.badRange };
  const query: ReviewQuery = {};
  if (f.status !== "all") query.status = f.status;
  if (f.result) query.result = f.result;
  if (f.code) query.code = f.code;
  if (f.outlet) query.outlet_id = f.outlet;
  if (f.from && isDay(f.from)) query.from = f.from;
  if (f.to && isDay(f.to)) query.to = f.to;
  return { ok: true, query };
}

/** Codes the screen can explain, for the code filter. */
export const KNOWN_CODES: readonly string[] = Object.keys(m.codes).sort();

/** The plain sentence of a code; an unknown code is shown as itself. */
export function codeText(code: string): string {
  if (!code) return m.noCode;
  return m.codes[code] ?? fill(m.unknownCode, { code });
}

/** "Penjualan" for order.complete; an unknown type is shown as itself. */
export function typeLabel(type: string): string {
  return m.types[type] ?? type;
}

export function resultLabel(item: SyncReview): string {
  if (item.held) return m.held;
  return m.result[item.result];
}

export function resultVariant(item: SyncReview): "destructive" | "warning" | "info" {
  if (item.held) return "info";
  return item.result === "rejected" ? "destructive" : "warning";
}

/** The one-line title of an item: "Penjualan · Struk K1-0007". */
export function headline(item: SyncReview): string {
  const s = item.summary;
  const number = s?.order_number ? fill(m.summary.order, { number: s.order_number }) : "";
  return number ? `${typeLabel(item.type)} · ${number}` : typeLabel(item.type);
}

/** What the server kept of the data, in plain words. Amounts come from the server as integer rupiah. */
export function summaryLines(
  item: SyncReview,
  timeZone: string,
  methodNames: readonly PaymentMethodName[] = [],
): string[] {
  const s = item.summary;
  const lines: string[] = [];
  if (item.actor_name) lines.push(fill(m.summary.actor, { name: item.actor_name }));
  if (!s) {
    lines.push(m.summary.none);
    return lines;
  }
  if (s.total !== undefined) lines.push(fill(m.summary.total, { amount: formatIDR(s.total) }));
  if (s.paid !== undefined) lines.push(fill(m.summary.paid, { amount: formatIDR(s.paid) }));
  if (s.lines !== undefined) lines.push(fill(m.summary.lines, { n: String(s.lines) }));
  if (s.payments !== undefined) lines.push(fill(m.summary.payments, { n: String(s.payments) }));
  if (s.methods && s.methods.length > 0)
    lines.push(
      fill(m.summary.methods, { list: s.methods.map((code) => methodName(code, methodNames)).join(", ") }),
    );
  if (s.reason) lines.push(fill(m.summary.reason, { reason: s.reason }));
  if (s.qty_delta) lines.push(fill(m.summary.qty, { qty: s.qty_delta }));
  if (s.created_at) lines.push(fill(m.summary.madeAt, { time: dateTimeIn(s.created_at, timeZone) }));
  lines.push(fill(m.summary.seq, { seq: String(item.device_seq) }));
  return lines;
}

export interface ReviewLink {
  href: string;
  label: string;
}

/**
 * Where to act on an item. A rejected sale was never saved, so it has no transaction page; a flagged one has.
 * A held item is decided on the devices screen.
 */
export function reviewLinks(item: SyncReview): ReviewLink[] {
  const links: ReviewLink[] = [];
  if (item.held) links.push({ href: "/admin/perangkat", label: m.links.devices });
  const s = item.summary;
  const saved = item.result === "needs_review" && !item.held;
  if (s?.order_id && (saved || item.type !== "order.complete"))
    links.push({ href: `/admin/transaksi/${s.order_id}`, label: m.links.order });
  if (s?.shift_id) links.push({ href: `/admin/shift/${s.shift_id}`, label: m.links.shift });
  return links;
}

export function resolvedText(item: SyncReview, timeZone: string): string {
  const time = dateTimeIn(item.resolved_at, timeZone);
  return item.resolver_name
    ? fill(m.detail.resolved, { name: item.resolver_name, time })
    : fill(m.detail.resolvedNoName, { time });
}

export function reviewProblemText(problem: ApiProblem): string {
  return problemSentence(problem, m.errors, { forbidden: m.forbidden, notFound: m.errors.not_found });
}
