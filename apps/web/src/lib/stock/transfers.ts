// Stock transfers between outlets (PKG-01). The server holds the document and writes the movements; this file only
// turns what people type into request lines, says what is left to receive, and which buttons a transfer allows.
// Quantities are the stock rule of `qty.ts` (whole thousandths, comma or dot), never a float.
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import type { StockTransfer, StockTransferLine, TransferStatus } from "./api.js";
import { fromApi, parseQty, toApi } from "./qty.js";

export const TRANSFER_MAX_LINES = 500;

export const transferTone: Record<TransferStatus, "warning" | "info" | "success" | "secondary"> = {
  draft: "warning",
  sent: "info",
  received: "success",
  cancelled: "secondary",
};

export interface DraftLine {
  variant_id: string;
  /** What was typed ("12,5"). */
  qty: string;
}

export type LinesResult =
  | { ok: true; lines: { variant_id: string; qty: string }[] }
  | { ok: false; reason: "empty" | "invalid" | "too_many"; variantId?: string };

/** The lines of a draft for the API: at least one, each above zero. The first bad row is named. */
export function toRequestLines(draft: readonly DraftLine[]): LinesResult {
  if (draft.length === 0) return { ok: false, reason: "empty" };
  if (draft.length > TRANSFER_MAX_LINES) return { ok: false, reason: "too_many" };
  const lines: { variant_id: string; qty: string }[] = [];
  for (const row of draft) {
    const q = parseQty(row.qty);
    if (!q.ok || q.milli <= 0) return { ok: false, reason: "invalid", variantId: row.variant_id };
    lines.push({ variant_id: row.variant_id, qty: toApi(q.milli) });
  }
  return { ok: true, lines };
}

/** What a line still waits for at the destination, in thousandths (never below zero). */
export function remainingMilli(line: Pick<StockTransferLine, "qty" | "received_qty">): number {
  const sent = fromApi(line.qty) ?? 0;
  const got = fromApi(line.received_qty) ?? 0;
  return Math.max(0, sent - got);
}

export type ReceiveResult =
  | { ok: true; lines: { variant_id: string; qty: string }[] }
  | { ok: false; reason: "invalid" | "exceeds"; variantId: string };

/**
 * The quantities typed for this receipt (empty = nothing arrived for that line). A line above what is still due is
 * refused here, as the server would (`receive_exceeds_sent`).
 */
export function toReceiveLines(
  transfer: StockTransfer,
  typed: Readonly<Record<string, string>>,
): ReceiveResult {
  const lines: { variant_id: string; qty: string }[] = [];
  for (const line of transfer.lines) {
    const text = (typed[line.variant_id] ?? "").trim();
    if (text === "") continue;
    const q = parseQty(text);
    if (!q.ok || q.milli <= 0) return { ok: false, reason: "invalid", variantId: line.variant_id };
    if (q.milli > remainingMilli(line)) return { ok: false, reason: "exceeds", variantId: line.variant_id };
    lines.push({ variant_id: line.variant_id, qty: toApi(q.milli) });
  }
  return { ok: true, lines };
}

/** Everything still due on every line, as the starting text of the receive form ("12,5"). */
export function dueText(transfer: StockTransfer): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of transfer.lines) {
    const left = remainingMilli(line);
    if (left > 0) out[line.variant_id] = toApi(left).replace(".", ",");
  }
  return out;
}

export interface TransferActions {
  edit: boolean;
  send: boolean;
  cancel: boolean;
  receive: boolean;
}

/**
 * The buttons of a transfer. Scope is the server's call (403/404); this only follows the state: a draft can change,
 * send and cancel; a sent one can be received; a closed one has none.
 */
export function actionsOf(transfer: Pick<StockTransfer, "status">, canWrite: boolean): TransferActions {
  if (!canWrite) return { edit: false, send: false, cancel: false, receive: false };
  return {
    edit: transfer.status === "draft",
    send: transfer.status === "draft",
    cancel: transfer.status === "draft",
    receive: transfer.status === "sent",
  };
}

/** Lines that were sent short and never arrived (only on a received transfer). */
export function shortLines(transfer: StockTransfer): StockTransferLine[] {
  return transfer.lines.filter((l) => {
    const short = fromApi(l.short_qty);
    return short !== null && short > 0;
  });
}

/** One sentence for a refused transfer call, with the texts of this screen's codes first. */
export function transferProblemText(problem: ApiProblem, texts: Record<string, string>): string {
  return problemSentence(problem, { ...texts });
}
