import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";

const e = messages.settings.errors;

/** One Indonesian sentence for a refused settings or outlet call. Codes first, then status. */
export function settingsProblemText(problem: ApiProblem): string {
  switch (problem.code) {
    case "reauth_required":
    case "plan_outlet_limit":
    case "outlet_code_taken":
    case "outlet_exists":
      return e[problem.code];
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
      return problem.fields?.length ? e.validation : (problem.detail ?? e.validation);
    default:
      return e.unknown;
  }
}
