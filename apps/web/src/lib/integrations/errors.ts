import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";

const e = messages.integrations.errors;

/** One Indonesian sentence for a refused integrations call. Codes first, then status. */
export function integrationsProblemText(problem: ApiProblem): string {
  switch (problem.code) {
    case "reauth_required":
    case "limit_reached":
    case "webhook_url_invalid":
    case "event_unknown":
    case "scope_unknown":
    case "already_revoked":
    case "delivery_pending":
      return e[problem.code];
    case "api_key_not_found":
    case "webhook_not_found":
    case "delivery_not_found":
      return e.not_found;
  }
  switch (problem.status) {
    case 0:
      return e.network;
    case 401:
      return e.unauthenticated;
    case 403:
      return e.forbidden;
    case 400:
    case 422:
      return e.validation;
    default:
      return e.unknown;
  }
}
