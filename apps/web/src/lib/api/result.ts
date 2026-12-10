import type { ApiProblem } from "../catalog/errors.js";

export type Result<T> = { ok: true; data: T; etag: string | null } | { ok: false; problem: ApiProblem };

export interface Fetched<T> {
  data?: T;
  error?: unknown;
  response: Response;
}

/** The problem+json the server sent (RFC 9457), with `Retry-After` in seconds when it asked us to wait. */
export function problemOf(answer: Fetched<unknown>): ApiProblem {
  const body = (answer.error ?? {}) as { code?: unknown; detail?: unknown; errors?: unknown };
  const wait = Number(answer.response.headers.get("Retry-After"));
  const fields = Array.isArray(body.errors)
    ? body.errors.flatMap((raw: unknown) => {
        const e = (raw ?? {}) as { field?: unknown; code?: unknown; message?: unknown };
        return typeof e.field === "string"
          ? [{ field: e.field, code: String(e.code ?? ""), message: String(e.message ?? "") }]
          : [];
      })
    : [];
  return {
    status: answer.response.status,
    code: typeof body.code === "string" ? body.code : "",
    ...(typeof body.detail === "string" ? { detail: body.detail } : {}),
    ...(Number.isFinite(wait) && wait > 0 ? { retryAfter: wait } : {}),
    ...(fields.length > 0 ? { fields } : {}),
  };
}

/**
 * True when the server keeps this refusal under the request's `Idempotency-Key` (httpx/idempotency.go: every 4xx except
 * 401, 403 and 429; a 409 `idempotency_in_progress` means the first try is still running, so it is kept too).
 * The same key with a changed body is then answered `422 idempotency_key_reused`, so a form that fixes its input
 * after such a refusal must make a new key. After a network failure or a 5xx nothing is kept: the same key is
 * right there, because the first try may have gone through.
 */
export function refusalKept(problem: ApiProblem): boolean {
  const { status, code } = problem;
  if (status < 400 || status >= 500) return false;
  if (status === 401 || status === 403 || status === 429) return false;
  return !(status === 409 && code === "idempotency_in_progress");
}

/** Turns an openapi-fetch answer into a Result; the error body is a problem+json when the server made it. */
export function settle<T>(answer: Fetched<T>): Result<T> {
  if (answer.data !== undefined)
    return { ok: true, data: answer.data, etag: answer.response.headers.get("ETag") };
  return { ok: false, problem: problemOf(answer) };
}

/** For answers without a body (204): success is the status, not the data. */
export function settleEmpty(answer: Fetched<unknown>): Result<null> {
  if (answer.response.ok) return { ok: true, data: null, etag: null };
  return { ok: false, problem: problemOf(answer) };
}

/** Wraps a call so a dropped connection becomes a problem with status 0 instead of an exception. */
export async function guard<T>(run: () => Promise<Fetched<T>>): Promise<Result<T>> {
  try {
    return settle(await run());
  } catch {
    return { ok: false, problem: { status: 0, code: "network" } };
  }
}

export async function guardEmpty(run: () => Promise<Fetched<unknown>>): Promise<Result<null>> {
  try {
    return settleEmpty(await run());
  } catch {
    return { ok: false, problem: { status: 0, code: "network" } };
  }
}
