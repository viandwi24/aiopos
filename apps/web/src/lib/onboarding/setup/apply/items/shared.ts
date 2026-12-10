import type { ItemResult } from "../executor.js";
import type { ApplyResult } from "../types.js";

export const ok = (id: string): ItemResult => ({ id, status: "ok" });
export const skipped = (id: string, code: string): ItemResult => ({ id, status: "skipped", code });
export const failed = (id: string, code: string): ItemResult => ({ id, status: "failed", code });

/** The short code of a refusal: the server's code, else `http_<status>`, else `network`. Never the body or detail. */
export function codeOf(problem: { status: number; code: string }): string {
  if (problem.code) return problem.code;
  return problem.status === 0 ? "network" : `http_${problem.status}`;
}

export function fail<T>(id: string, r: Extract<ApplyResult<T>, { ok: false }>): ItemResult {
  return failed(id, codeOf(r.problem));
}

export const key = (name: string): string => name.replace(/\s+/g, " ").trim().toLowerCase();
