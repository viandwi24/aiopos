// Dynamic QRIS (CORE-17): `POST /v1/payment-intents`, `GET /v1/payment-intents/{id}` and `.../cancel`. Needs the
// internet: any call without an answer is `offline`. Network code lives in src/lib/api (apps/pos/AGENTS.md); the
// cashier flow (cashier/qris.ts) only sees the `IntentApi` shape.

import { type ApiClient, createApiClient } from "@pos/contracts";

export type IntentStatus = "pending" | "captured" | "expired" | "cancelled" | "failed";

export interface PaymentIntent {
  id: string;
  order_id: string;
  method_code: string;
  amount: number;
  status: IntentStatus;
  qr_payload: string;
  /** The sale window: the bill is open until then. */
  expires_at: string;
  /** When the QR code itself dies (Piti: minutes, much sooner than `expires_at`); null or absent: it lives as long as the bill. */
  qr_expires_at?: string | null;
  captured_amount: number | null;
}

export interface CreateIntent {
  /** Made on the device (UUIDv7); also the idempotency key, so a resend never makes a second bill. */
  id: string;
  order_id: string;
  method_code: string;
  amount: number;
  actor_id: string;
}

/**
 * `offline`: no answer. `unavailable`: provider off or failing (503), pick another method. `refused`: 409 / 422
 * (method not QRIS or off, unknown cashier, same id with other content). `not_found`: 404. `failed`: the rest.
 */
export type IntentFailure =
  | "offline"
  | "unavailable"
  | "refused"
  | "not_ready"
  | "unsupported"
  | "not_found"
  | "failed";
export type IntentResult = { ok: true; intent: PaymentIntent } | { ok: false; reason: IntentFailure };

export interface IntentApi {
  create(input: CreateIntent): Promise<IntentResult>;
  get(id: string): Promise<IntentResult>;
  cancel(id: string): Promise<IntentResult>;
  /** `POST .../renew-qr` (CORE-38): a fresh QR for the same bill. `refused` (409): not pending or not renewable. */
  renew(id: string): Promise<IntentResult>;
}

export interface IntentApiOptions {
  baseUrl: string;
  readToken: () => Promise<string | undefined>;
  fetch?: typeof fetch;
  timeoutMs?: number;
}

const STATUSES: ReadonlyArray<string> = ["pending", "captured", "expired", "cancelled", "failed"];

/** The answer body as a `PaymentIntent`, or null when it is not one. Exported for tests. */
export function readIntent(d: unknown): PaymentIntent | null {
  if (!d || typeof d !== "object") return null;
  const o = d as Record<string, unknown>;
  if (typeof o.id !== "string" || typeof o.status !== "string" || !STATUSES.includes(o.status)) return null;
  if (typeof o.qr_payload !== "string" || typeof o.expires_at !== "string") return null;
  if (!Number.isSafeInteger(o.amount)) return null;
  return {
    id: o.id,
    order_id: String(o.order_id ?? ""),
    method_code: String(o.method_code ?? ""),
    amount: o.amount as number,
    status: o.status as IntentStatus,
    qr_payload: o.qr_payload,
    expires_at: o.expires_at,
    qr_expires_at: typeof o.qr_expires_at === "string" ? o.qr_expires_at : null,
    captured_amount: Number.isSafeInteger(o.captured_amount) ? (o.captured_amount as number) : null,
  };
}

/** The problem `code` of an error answer, or "" when there is none. Exported for tests. */
export function problemCode(body: unknown): string {
  const code = body && typeof body === "object" ? (body as { code?: unknown }).code : undefined;
  return typeof code === "string" ? code : "";
}

function failure(status: number, body?: unknown): IntentFailure {
  const code = problemCode(body);
  // 422 `payment_account_not_ready` (the route's provider has no active account) and `payment_method_unsupported` (the
  // method is not an active QRIS one) are definite: the owner has to fix something, another method works meanwhile.
  if (code === "payment_account_not_ready") return "not_ready";
  if (code === "payment_method_unsupported") return "unsupported";
  if (status === 503) return "unavailable";
  if (status === 404) return "not_found";
  if (status === 409 || status === 422) return "refused";
  return "failed";
}

export function makeIntentApi(options: IntentApiOptions): IntentApi {
  const send = options.fetch ?? ((req: Request) => globalThis.fetch(req));
  const timeoutMs = options.timeoutMs ?? 15_000;
  const client: ApiClient = createApiClient(options.baseUrl, {
    fetch: async (req: Request) => {
      const token = await options.readToken();
      if (!token) throw new Error("no device token");
      req.headers.set("Authorization", `Bearer ${token}`);
      const stop = new AbortController();
      const timer = setTimeout(() => stop.abort(), timeoutMs);
      try {
        return await send(new Request(req, { signal: stop.signal }));
      } finally {
        clearTimeout(timer);
      }
    },
  });
  const answer = (res: { response: Response; data?: unknown; error?: unknown }): IntentResult => {
    if (!res.response.ok) return { ok: false, reason: failure(res.response.status, res.error) };
    const intent = readIntent(res.data);
    return intent ? { ok: true, intent } : { ok: false, reason: "failed" };
  };
  const path = (intent_id: string) => ({ params: { path: { intent_id } } });

  return {
    async create(input) {
      try {
        return answer(
          await client.POST("/payment-intents", {
            params: { header: { "Idempotency-Key": input.id } },
            body: input,
          }),
        );
      } catch {
        return { ok: false, reason: "offline" };
      }
    },
    async get(id) {
      try {
        return answer(await client.GET("/payment-intents/{intent_id}", path(id)));
      } catch {
        return { ok: false, reason: "offline" };
      }
    },
    async renew(id) {
      try {
        return answer(await client.POST("/payment-intents/{intent_id}/renew-qr", path(id)));
      } catch {
        return { ok: false, reason: "offline" };
      }
    },
    async cancel(id) {
      try {
        return answer(await client.POST("/payment-intents/{intent_id}/cancel", path(id)));
      } catch {
        return { ok: false, reason: "offline" };
      }
    },
  };
}
