import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

const m = messages.staff.errors;

/** One Indonesian sentence for a refused staff call. Known codes first (never renamed on the server), then the status. */
export function staffProblemText(problem: ApiProblem): string {
  switch (problem.code) {
    case "reauth_required":
    case "id_taken":
    case "pin_taken":
    case "pin_length":
    case "pin_required":
    case "last_owner":
    case "cannot_disable_self":
    case "cannot_grant":
    case "outlet_invalid":
      return m[problem.code];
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
    case 422:
      return fill(m.validation, { detail: problem.detail ?? problem.code });
    default:
      return m.unknown;
  }
}
