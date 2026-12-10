import { messages } from "#lib";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";
import { formatBytes } from "./rules.js";

const e = messages.files.errors;

/** One Indonesian sentence for a refused upload or logo change. */
export function filesProblemText(problem: ApiProblem, maxBytes: number): string {
  switch (problem.code) {
    case "storage_quota_exceeded":
      return e.quota;
    case "storage_disabled":
      return e.disabled;
    case "payload_too_large":
      return fill(e.tooLarge, { max: formatBytes(maxBytes) });
  }
  if (problem.status === 422) {
    const field = problem.fields?.[0];
    if (field?.code === "too_many_pixels") return e.pixels;
    if (field?.field === "file" && field.message.includes("WebP")) return e.webp;
    if (field?.field === "file") return e.type;
    return e.notFound;
  }
  switch (problem.status) {
    case 0:
      return e.network;
    case 403:
      return e.forbidden;
    case 404:
      return e.notFound;
    case 413:
      return fill(e.tooLarge, { max: formatBytes(maxBytes) });
    case 503:
      return e.disabled;
    default:
      return e.unknown;
  }
}
