// Rules of the reconciliation screen that do not need a browser (tested with bun test).
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import type { ProviderInfo, ReconRow, ReconStatus } from "./reconcile-api.js";

const m = messages.reconcile;

export const MAX_NOTE = 200;
export const MAX_CSV_BYTES = 1 << 20;
export const PAGE_SIZE = 50;
export const STATUSES: ReconStatus[] = [
  "amount_mismatch",
  "missing_in_pos",
  "missing_in_provider",
  "unsettled",
  "matched",
];

export function problemTextOf(problem: ApiProblem): string {
  return problemSentence(problem, m.errors, { forbidden: m.forbidden });
}

export function statusText(status: string): string {
  return m.status[status] ?? status;
}

/** matched is calm, unsettled is only information, the rest wants a person to look. */
export function statusVariant(status: string): "success" | "info" | "warning" | "destructive" {
  if (status === "matched") return "success";
  if (status === "unsettled") return "info";
  if (status === "amount_mismatch") return "destructive";
  return "warning";
}

/** Provider minus POS, when both sides have an amount; null otherwise. */
export function differenceOf(row: Pick<ReconRow, "provider_gross" | "pos_amount">): number | null {
  if (row.provider_gross == null || row.pos_amount == null) return null;
  return row.provider_gross - row.pos_amount;
}

/** A difference worth a note: anything but matched and the "not settled yet" information. */
export function needsAttention(status: string): boolean {
  return status !== "matched" && status !== "unsettled";
}

export function noteError(note: string): string | null {
  const n = note.trim();
  return n === "" || n.length > MAX_NOTE ? m.match.noteRequired : null;
}

/** Providers that can make QRIS charges: the only ones a route may name. */
export function qrisProviders(list: ProviderInfo[]): ProviderInfo[] {
  return list.filter((p) => p.qris);
}

export function pullProviders(list: ProviderInfo[]): ProviderInfo[] {
  return list.filter((p) => p.settlement);
}

/** Why a route cannot be saved; null when fine. */
export function routeError(primary: string, fallback: string): string | null {
  if (fallback !== "" && primary === "") return m.routes.needPrimary;
  if (fallback !== "" && fallback === primary) return m.routes.sameProvider;
  return null;
}

/** Page window text, 1-based: "51-100 dari 230". */
export function pageWindow(offset: number, shown: number, total: number): { from: number; to: number } {
  if (total === 0 || shown === 0) return { from: 0, to: 0 };
  return { from: offset + 1, to: offset + shown };
}
