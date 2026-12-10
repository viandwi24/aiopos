// Data export (CORE-36) and support access (US-152): status words and refusals.
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import type { DataExport, SupportGrant } from "./api.js";

const e = messages.data.export;
const s = messages.data.support;

export type ExportState = "pending" | "ready" | "failed" | "expired";

/** A ready export past its expiry cannot be downloaded any more: it is shown as expired. */
export function exportState(x: DataExport, now: Date = new Date()): ExportState {
  if (x.status === "ready" && x.expires_at && new Date(x.expires_at).getTime() <= now.getTime())
    return "expired";
  return x.status;
}

export function exportStateText(state: ExportState): string {
  return e[state];
}

export function exportTone(state: ExportState): "success" | "warning" | "destructive" | "secondary" {
  switch (state) {
    case "ready":
      return "success";
    case "pending":
      return "warning";
    case "failed":
      return "destructive";
    default:
      return "secondary";
  }
}

/** Total rows of every file in the zip. */
export function totalRows(x: DataExport): number {
  return Object.values(x.row_counts ?? {}).reduce((sum, n) => sum + n, 0);
}

export function exportProblemText(problem: ApiProblem): string {
  return problemSentence(problem, e.errors, { forbidden: messages.data.page.forbidden });
}

export function supportProblemText(problem: ApiProblem): string {
  return problemSentence(problem, s.errors, { forbidden: messages.data.page.forbidden });
}

/** Hours an owner can pick. The server's limit (72 by default) refuses anything longer. */
export const GRANT_HOURS: readonly number[] = [1, 4, 24, 72];

export function activeGrant(grants: readonly SupportGrant[]): SupportGrant | null {
  return grants.find((g) => g.status === "active") ?? null;
}

export function zipName(x: DataExport): string {
  return x.file_name ?? `ekspor-data-${x.id}.zip`;
}
