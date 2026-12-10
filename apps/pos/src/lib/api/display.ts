// The device-role calls (PKG-02, docs/specs/device-roles.md): the cashier publishes what the customer display shows
// (`PUT /v1/display/state`), a display asks for it again when it starts (`POST /v1/display/hello`), and the queue
// screen reads the board (`GET /v1/queue`). Network code lives in src/lib/api (apps/pos/AGENTS.md). Every failure is
// "no answer": a display is advice, and a cashier that cannot reach the server keeps selling.

import { type ApiClient, createApiClient, type Schemas } from "@pos/contracts";

export type DisplayState = Schemas["DisplayState"];
export type QueueBoard = { preparing: QueueEntry[]; ready: QueueEntry[] };
export interface QueueEntry {
  number: string;
  since: string;
}

export interface DisplayApi {
  /** Cashier: publish. How many customer displays the outlet has, or null when there is no answer. */
  publish(state: DisplayState): Promise<number | null>;
  /** Customer display: ask the cashiers of the outlet to publish again. */
  hello(): Promise<boolean>;
  /** Queue screen: the board, or null when there is no answer. */
  queue(): Promise<QueueBoard | null>;
}

export interface DisplayApiOptions {
  baseUrl: string;
  readToken: () => Promise<string | undefined>;
  fetch?: typeof fetch;
  timeoutMs?: number;
}

const isEntry = (e: unknown): e is QueueEntry =>
  typeof e === "object" &&
  e !== null &&
  typeof (e as QueueEntry).number === "string" &&
  typeof (e as QueueEntry).since === "string";

/** A board as the server sends it; anything that is not one is null. Exported for tests. */
export function readBoard(d: unknown): QueueBoard | null {
  if (!d || typeof d !== "object") return null;
  const o = d as Record<string, unknown>;
  if (!Array.isArray(o.preparing) || !Array.isArray(o.ready)) return null;
  return { preparing: o.preparing.filter(isEntry), ready: o.ready.filter(isEntry) };
}

export function makeDisplayApi(options: DisplayApiOptions): DisplayApi {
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
  return {
    async publish(state) {
      try {
        const res = await client.PUT("/display/state", { body: state });
        const n = (res.data as { displays?: unknown } | undefined)?.displays;
        return res.response.ok && typeof n === "number" && Number.isSafeInteger(n) ? n : null;
      } catch {
        return null;
      }
    },
    async hello() {
      try {
        return (await client.POST("/display/hello")).response.ok;
      } catch {
        return false;
      }
    },
    async queue() {
      try {
        const res = await client.GET("/queue");
        return res.response.ok ? readBoard(res.data) : null;
      } catch {
        return null;
      }
    },
  };
}
