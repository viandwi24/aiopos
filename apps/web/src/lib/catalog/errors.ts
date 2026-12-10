import { messages } from "#lib";
import { fill } from "./text.js";

/** What the API said when it refused (RFC 9457 `problem+json`), or `network` when no answer came. */
export interface ApiProblem {
  status: number;
  code: string;
  detail?: string;
  /** Seconds the server asked us to wait (429, 503). */
  retryAfter?: number;
  /** Fields a 422 named (`errors` of the problem), so a form can put each message under its input. */
  fields?: { field: string; code: string; message: string }[];
}

const m = messages.catalog.errors;

/**
 * One Indonesian sentence for a problem. Known codes first, then the HTTP status.
 * `last_active_variant` reads differently when the cashier was restoring a product, not archiving a variant.
 */
export function problemText(problem: ApiProblem, action?: "restore"): string {
  switch (problem.code) {
    case "sku_taken":
      return m.sku_taken;
    case "last_active_variant":
      return action === "restore" ? m.restore_no_active_variant : m.last_active_variant;
  }
  switch (problem.status) {
    case 0:
      return m.network;
    case 401:
      return m.unauthenticated;
    case 403:
      return m.forbidden;
    case 404:
      return m.notFound;
    case 412:
      return m.version_conflict;
    case 422:
      return fill(m.validation, { detail: problem.detail ?? problem.code });
    default:
      return m.unknown;
  }
}
