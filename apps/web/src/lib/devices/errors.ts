import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";

const m = messages.devices.errors;

/** One Indonesian sentence for a refused device call. */
export function deviceProblemText(problem: ApiProblem): string {
  switch (problem.status) {
    case 0:
      return m.network;
    case 401:
      return m.unauthenticated;
    case 403:
      return m.forbidden;
    case 404:
      return m.notFound;
    default:
      return m.unknown;
  }
}
