import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";

const e = messages.piti.errors;

/** One Indonesian sentence for a refused Pembayaran digital call: this screen's codes first, then the shared ones. */
export function pitiProblemText(problem: ApiProblem): string {
  if (problem.code === "piti_rejected")
    return fill(e.piti_rejected ?? "", { detail: problem.detail ?? "" }).trim();
  return problemSentence(problem, e, { forbidden: e.forbidden ?? "" });
}
