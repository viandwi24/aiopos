import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

const e = messages.common.errors;

/**
 * One Indonesian sentence for a refused call, from a screen's own words for known codes and statuses, then the
 * shared ones. `known` maps an API `code` (never renamed on the server) to a sentence.
 */
export function problemSentence(
  problem: ApiProblem,
  known: Readonly<Record<string, string>> = {},
  overrides: { forbidden?: string; notFound?: string } = {},
): string {
  const own = known[problem.code];
  if (own !== undefined) return own;
  if (problem.code === "outlet_out_of_scope") return e.outlet_out_of_scope;
  switch (problem.status) {
    case 0:
      return e.network;
    case 401:
      return e.unauthenticated;
    case 403:
      return overrides.forbidden ?? e.forbidden;
    case 404:
      return overrides.notFound ?? e.notFound;
    case 429:
      return e.rateLimited;
    case 400:
    case 409:
    case 413:
    case 422:
      return fill(e.validation, { detail: problem.detail ?? problem.code });
    default:
      return e.unknown;
  }
}
