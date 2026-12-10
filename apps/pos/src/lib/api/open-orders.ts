// The "sedang dibuka" hold on an open bill (CORE-14 rule 5): `POST` / `DELETE /v1/open-orders/{id}/claim`.
// Network code lives in src/lib/api (apps/pos/AGENTS.md). Every failure answers null: the hold is advice, and an
// offline cashier keeps working (the server flags a double payment instead).

import { type ApiClient, createApiClient } from "@pos/contracts";

export interface ClaimAnswer {
  granted: boolean;
  device_id: string;
  device_code: string;
  expires_at: string;
}

export interface ClaimClient {
  /** Take or renew the hold. `gone`: the bill is no longer open on the server. Null: no answer (offline). */
  claim(orderId: string): Promise<ClaimAnswer | "gone" | null>;
  release(orderId: string): Promise<void>;
}

export interface ClaimClientOptions {
  baseUrl: string;
  readToken: () => Promise<string | undefined>;
  fetch?: typeof fetch;
  timeoutMs?: number;
}

export function makeClaimClient(options: ClaimClientOptions): ClaimClient {
  const send = options.fetch ?? ((req: Request) => globalThis.fetch(req));
  const timeoutMs = options.timeoutMs ?? 10_000;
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
  const path = (order_id: string) => ({ params: { path: { order_id } } });

  return {
    async claim(orderId) {
      try {
        const res = await client.POST("/open-orders/{order_id}/claim", path(orderId));
        if (res.response.status === 404) return "gone";
        const d = res.data;
        if (!res.response.ok || !d || typeof d.granted !== "boolean") return null;
        return {
          granted: d.granted,
          device_id: String(d.device_id),
          device_code: String(d.device_code),
          expires_at: String(d.expires_at),
        };
      } catch {
        return null;
      }
    },
    async release(orderId) {
      try {
        await client.DELETE("/open-orders/{order_id}/claim", path(orderId));
      } catch {
        // The hold runs out by itself after 2 minutes.
      }
    },
  };
}
