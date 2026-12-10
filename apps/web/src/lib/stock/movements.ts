// The stock history (kartu stok, CORE-28): words for a movement's reason and source, the link to where it came
// from, and the filter kept in the URL so a link from a level row opens one variant's history.
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";
import type { MovementQuery, StockMovement, StockReason } from "./api.js";

const m = messages.stock;

/** Reasons a person can filter on; purchase and transfers are not in the MVP (A-07). */
export const FILTER_REASONS: readonly StockReason[] = [
  "sale",
  "void",
  "refund",
  "adjustment_in",
  "adjustment_out",
  "opname",
  "initial",
];

/** "Penjualan", or "Penyesuaian keluar · Rusak" when an adjustment says why. */
export function reasonText(movement: Pick<StockMovement, "reason" | "adjust_reason">): string {
  const base = m.reasons[movement.reason] ?? movement.reason;
  return movement.adjust_reason ? `${base} · ${m.adjustReasons[movement.adjust_reason]}` : base;
}

export type ReasonTone = "success" | "destructive" | "info" | "secondary";

/** Badge tone: sales and losses read red, things coming back green, counts blue. */
export function reasonTone(reason: StockReason): ReasonTone {
  switch (reason) {
    case "sale":
    case "adjustment_out":
    case "transfer_out":
      return "destructive";
    case "void":
    case "refund":
    case "adjustment_in":
    case "purchase":
    case "transfer_in":
    case "initial":
      return "success";
    case "opname":
      return "info";
    default:
      return "secondary";
  }
}

export interface Source {
  label: string;
  /** Null when there is no screen to open (an adjustment, an import). */
  href: string | null;
}

/**
 * Where a movement came from. A sale or void opens the order; a refund has the refund id, so it opens the
 * transactions list searched by the receipt number; an opname opens the count.
 */
export function movementSource(
  movement: Pick<StockMovement, "ref_type" | "ref_id" | "ref_number" | "reason">,
): Source | null {
  const s = m.history.source;
  const number = movement.ref_number ?? "";
  switch (movement.ref_type) {
    case "order":
      return {
        label: number ? fill(s.order, { number }) : s.orderNoNumber,
        href: movement.ref_id ? `/admin/transaksi/${movement.ref_id}` : null,
      };
    case "refund":
      return {
        label: number ? fill(s.refund, { number }) : s.refundNoNumber,
        href: number ? `/admin/transaksi?${new URLSearchParams({ by: "number", q: number })}` : null,
      };
    case "stock_count":
      return { label: s.stock_count, href: movement.ref_id ? `/admin/stok/opname/${movement.ref_id}` : null };
    case "adjustment":
      return { label: s.adjustment, href: null };
    case "product_import":
      return { label: s.product_import, href: null };
    default:
      return null;
  }
}

/** Who made it: the person, then the tablet; "Sistem" when neither is known. */
export function actorText(movement: Pick<StockMovement, "actor_name" | "device_name">): string {
  const parts = [movement.actor_name, movement.device_name].filter(
    (p): p is string => !!p && p.trim() !== "",
  );
  return parts.length > 0 ? parts.join(" · ") : m.history.system;
}

/**
 * True when the server wrote the movement well after it happened (an offline sale synced late), so the row can
 * say both times. Five minutes is the threshold: below that it is ordinary sync delay.
 */
export function recordedLate(movement: Pick<StockMovement, "created_at" | "recorded_at">): boolean {
  const happened = Date.parse(movement.created_at);
  const recorded = Date.parse(movement.recorded_at);
  return Number.isFinite(happened) && Number.isFinite(recorded) && recorded - happened > 5 * 60_000;
}

export interface HistoryFilter {
  outlet: string;
  variant: string;
  reason: StockReason | "";
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function historyFromUrl(params: Pick<URLSearchParams, "get">): HistoryFilter {
  const id = (v: string | null) => (v && UUID.test(v) ? v : "");
  const reason = params.get("reason") ?? "";
  return {
    outlet: id(params.get("outlet")),
    variant: id(params.get("variant")),
    reason: (FILTER_REASONS as readonly string[]).includes(reason) ? (reason as StockReason) : "",
  };
}

export function historyToUrl(filter: HistoryFilter): string {
  const p = new URLSearchParams();
  if (filter.variant) p.set("variant", filter.variant);
  if (filter.outlet) p.set("outlet", filter.outlet);
  if (filter.reason) p.set("reason", filter.reason);
  const text = p.toString();
  return text ? `?${text}` : "";
}

export function historyQuery(filter: HistoryFilter): MovementQuery {
  return {
    ...(filter.outlet ? { outlet_id: filter.outlet } : {}),
    ...(filter.variant ? { variant_id: filter.variant } : {}),
    ...(filter.reason ? { reason: filter.reason } : {}),
  };
}

/** One sentence for a refused stock call, with this screen's own codes first. */
export function stockProblemText(problem: ApiProblem): string {
  return problemSentence(problem, { ...m.counts.errors });
}
