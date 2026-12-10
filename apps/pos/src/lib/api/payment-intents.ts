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
  expires_at: string;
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
export type IntentFailure = "offline" | "unavailable" | "refused" | "not_found" | "failed";
export type IntentResult = { ok: true; intent: PaymentIntent } | { ok: false; reason: IntentFailure };

export interface IntentApi {
  create(input: CreateIntent): Promise<IntentResult>;
  get(id: string): Promise<IntentResult>;
  cancel(id: string): Promise<IntentResult>;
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
    captured_amount: Number.isSafeInteger(o.captured_amount) ? (o.captured_amount as number) : null,
  };
}

function failure(status: number): IntentFailure {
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
  const answer = (res: { response: Response; data?: unknown }): IntentResult => {
    if (!res.response.ok) return { ok: false, reason: failure(res.response.status) };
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
    async cancel(id) {
      try {
        return answer(await client.POST("/payment-intents/{intent_id}/cancel", path(id)));
      } catch {
        return { ok: false, reason: "offline" };
      }
    },
  };
}
