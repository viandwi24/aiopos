import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";

const modules = messages.platform.modules.errors;
const tally = messages.platform.tally.errors;

/** One Indonesian sentence for a refused module call. 404 means the server does not have the switches yet. */
export function moduleProblemText(problem: ApiProblem): string {
  if (problem.code === "module_dependency_missing") return modules.module_dependency_missing;
  if (problem.code === "module_has_dependents") return modules.module_has_dependents;
  if (problem.code === "module_payment_required") return modules.module_payment_required;
  if (problem.code === "module_price_not_set") return modules.module_price_not_set;
  // The server has the switches; it is this one module it does not know.
  if (problem.code === "module_unknown") return modules.module_unknown;
  switch (problem.status) {
    case 0:
      return modules.network;
    case 401:
      return modules.unauthenticated;
    case 403:
      return modules.forbidden;
    case 404:
      return modules.unavailable;
    default:
      return modules.unknown;
  }
}

/** One Indonesian sentence for a refused daily-sales read. */
export function tallyProblemText(problem: ApiProblem): string {
  switch (problem.status) {
    case 0:
      return tally.network;
    case 403:
      return tally.forbidden;
    case 409:
      return tally.inactive;
    case 404:
      return tally.unavailable;
    default:
      return tally.unknown;
  }
}
