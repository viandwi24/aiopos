import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

const e = messages.onboarding.errors;

function waitText(seconds: number): string {
  const w = messages.auth.wait;
  return seconds < 90
    ? fill(w.seconds, { n: Math.ceil(seconds) })
    : fill(w.minutes, { n: Math.ceil(seconds / 60) });
}

/** One Indonesian sentence for a refused sign-up, code, reset or business call. Codes first, then status. */
export function onboardingProblemText(problem: ApiProblem): string {
  switch (problem.code) {
    case "otp_invalid":
    case "otp_delivery_failed":
    case "account_exists":
    case "business_limit":
    case "business_exists":
    case "outlet_exists":
      return e[problem.code];
  }
  switch (problem.status) {
    case 0:
      return e.network;
    case 401:
      return e.unauthenticated;
    case 422:
      return problem.fields?.length ? e.validation : (problem.detail ?? e.validation);
    case 429:
      return problem.retryAfter ? fill(e.tooMany, { wait: waitText(problem.retryAfter) }) : e.tooManyNoWait;
    default:
      return e.unknown;
  }
}
