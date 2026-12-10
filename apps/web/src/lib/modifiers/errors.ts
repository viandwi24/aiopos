import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";

const e = messages.modifiers.errors;

/** One Indonesian sentence for a refused option-group call. */
export function modifierProblemText(problem: ApiProblem): string {
  if (problem.status === 412) return e.version_conflict;
  return problemSentence(
    problem,
    {
      modifier_min_exceeds_options: e.modifier_min_exceeds_options,
      modifier_limit: e.modifier_limit,
      id_taken: e.id_taken,
      version_conflict: e.version_conflict,
      precondition_failed: e.version_conflict,
    },
    { forbidden: e.forbidden, notFound: e.notFound },
  );
}
