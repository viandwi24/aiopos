// Loading and sending for the public order page. Never throws: every failure is a state the page can show.
import type { ApiClient, Schemas } from "@pos/contracts";
import type { CartLine } from "./cart.js";
import { orderBody } from "./cart.js";

export type Menu = Schemas["PublicQrMenu"];
export type Placed = Schemas["PublicQrOrder"];

export type MenuLoad =
  | { kind: "ok"; menu: Menu }
  | { kind: "expired" }
  | { kind: "not_found" }
  | { kind: "rate_limited"; retryAfter: number | null }
  | { kind: "error" };

export type SubmitResult =
  | { kind: "ok"; order: Placed }
  | { kind: "closed" }
  | { kind: "pending_limit" }
  | { kind: "expired" }
  | { kind: "pay_unavailable" }
  | { kind: "not_found" }
  | { kind: "invalid"; code: string }
  | { kind: "rate_limited"; retryAfter: number | null }
  | { kind: "error" };

const retryAfter = (r: Response): number | null => {
  const wait = Number(r.headers.get("Retry-After"));
  return Number.isFinite(wait) && wait > 0 ? wait : null;
};

const codeOf = (error: unknown): string => {
  const code = (error as { code?: unknown } | undefined)?.code;
  return typeof code === "string" ? code : "";
};

export async function loadMenu(client: ApiClient, token: string): Promise<MenuLoad> {
  try {
    const { data, error, response } = await client.GET("/public/qr/{token}", { params: { path: { token } } });
    if (data) return { kind: "ok", menu: data };
    if (response.status === 404 && codeOf(error) === "qr_expired") return { kind: "expired" };
    if (response.status === 404 || response.status === 400) return { kind: "not_found" };
    if (response.status === 429) return { kind: "rate_limited", retryAfter: retryAfter(response) };
    return { kind: "error" };
  } catch {
    return { kind: "error" };
  }
}

export async function sendOrder(
  client: ApiClient,
  token: string,
  id: string,
  lines: readonly CartLine[],
  name: string,
  note: string,
): Promise<SubmitResult> {
  try {
    const { data, error, response } = await client.POST("/public/qr/{token}/orders", {
      params: { path: { token } },
      body: orderBody(id, lines, name, note),
    });
    if (data) return { kind: "ok", order: data };
    const code = codeOf(error);
    if (response.status === 404) return { kind: code === "qr_expired" ? "expired" : "not_found" };
    if (response.status === 409) {
      if (code === "pay_now_unavailable") return { kind: "pay_unavailable" };
      return { kind: code === "qr_pending_limit" ? "pending_limit" : "closed" };
    }
    if (response.status === 429) return { kind: "rate_limited", retryAfter: retryAfter(response) };
    if (response.status === 422 || response.status === 400) return { kind: "invalid", code };
    return { kind: "error" };
  } catch {
    return { kind: "error" };
  }
}

export type StatusLoad =
  | { kind: "ok"; order: Placed }
  | { kind: "rate_limited"; retryAfter: number | null }
  | { kind: "error" };

/** The status of a sent order; a failure is a state the poller backs off on, never an exception. */
export async function loadStatus(client: ApiClient, token: string, id: string): Promise<StatusLoad> {
  try {
    const { data, response } = await client.GET("/public/qr/{token}/orders/{order_id}", {
      params: { path: { token, order_id: id } },
    });
    if (data) return { kind: "ok", order: data };
    if (response.status === 429) return { kind: "rate_limited", retryAfter: retryAfter(response) };
    return { kind: "error" };
  } catch {
    return { kind: "error" };
  }
}

/** The mock provider's "bayar" button (staging and dev only): the same answer as a status read. */
export async function simulatePay(client: ApiClient, token: string, id: string): Promise<StatusLoad> {
  try {
    const { data, response } = await client.POST("/public/qr/{token}/orders/{order_id}/simulate-pay", {
      params: { path: { token, order_id: id } },
    });
    if (data) return { kind: "ok", order: data };
    if (response.status === 429) return { kind: "rate_limited", retryAfter: retryAfter(response) };
    return { kind: "error" };
  } catch {
    return { kind: "error" };
  }
}

/** Polling pace: every 4 s while it works, then 8 s, 15 s and 30 s after failures; a Retry-After is obeyed. */
export const POLL_STEPS_MS = [4000, 8000, 15000, 30000] as const;
/** Automatic updates stop this long after the order was sent; the guest can still tap "Perbarui". */
export const POLL_GIVE_UP_MS = 10 * 60 * 1000;

/** The wait before the next poll after `failures` failed polls in a row (0 = the last one worked). */
export function nextPollDelay(failures: number, retryAfter: number | null): number {
  const step = POLL_STEPS_MS[Math.min(Math.max(failures, 0), POLL_STEPS_MS.length - 1)] ?? 30000;
  return retryAfter ? Math.max(step, retryAfter * 1000) : step;
}
