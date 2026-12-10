// The three sync calls (`/sync/push`, `/sync/pull`, `/sync/bootstrap`) as the `SyncTransport` the engine wants.
// Network code lives in src/lib/api (apps/pos/AGENTS.md): the engine and screens never see HTTP. The device
// token is read from the local store on every request, so a device that is paired again uses the new token
// without a restart.

import { type ApiClient, createApiClient } from "@pos/contracts";
import {
  type BootstrapReply,
  type Change,
  errorFromStatus,
  type Mutation,
  type MutationOutcome,
  type PullReply,
  type PushReply,
  type SyncTransport,
  TransportError,
} from "@pos/sync";
import type { PushAnswer } from "../cashier/openbill-repo";

export interface SyncTransportOptions {
  /** API root including /v1. */
  baseUrl: string;
  /** The device token, or nothing when the device is not paired. */
  readToken: () => Promise<string | undefined>;
  /** Tests pass a fake. */
  fetch?: typeof fetch;
  /** A call that gets no answer for this long counts as offline. Default 30 s. */
  timeoutMs?: number;
  /**
   * The server closed these shifts but wants a note (`note_required` on a `shift.close` answer, CORE-27 rule 3).
   * The engine keeps only result and code, so the transport reports this before handing the reply on. Awaited:
   * the request is stored before the outbox entry goes away. A failure here does not fail the push.
   */
  onNoteRequired?: (requests: Array<{ shift_id: string; closed_by: string }>) => Promise<void> | void;
  /**
   * Every answer of a push with what the server said beyond result and code (open bills: `stale_line_ids`,
   * `moved_to_order_id`, CORE-14). Awaited before the outbox entry goes; a failure here does not fail the push.
   */
  onAnswers?: (answers: PushAnswer[]) => Promise<void> | void;
}

const RESULTS = new Set(["applied", "duplicate", "needs_review", "rejected", "retry"]);

function retryAfter(res: Response): number | undefined {
  const n = Number(res.headers.get("Retry-After"));
  return Number.isFinite(n) && n > 0 ? n : undefined;
}

export function makeSyncTransport(options: SyncTransportOptions): SyncTransport {
  const timeoutMs = options.timeoutMs ?? 30_000;
  const send = options.fetch ?? ((req: Request) => globalThis.fetch(req));

  const client: ApiClient = createApiClient(options.baseUrl, {
    fetch: async (req: Request) => {
      const token = await options.readToken();
      if (!token) throw new TransportError("auth", "no device token");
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

  /** One call: a thrown network error is "offline", any non-2xx is classified by status. */
  async function call<T>(run: () => Promise<{ data?: T; response: Response }>): Promise<T> {
    let res: { data?: T; response: Response };
    try {
      res = await run();
    } catch (e) {
      if (e instanceof TransportError) throw e;
      throw new TransportError("offline", "no answer");
    }
    if (!res.response.ok) throw errorFromStatus(res.response.status, retryAfter(res.response));
    if (res.data === undefined) throw new TransportError("server", "empty reply");
    return res.data;
  }

  return {
    async push(mutations: Mutation[]): Promise<PushReply> {
      const data = await call(() => client.POST("/sync/push", { body: { mutations } }));
      const results: MutationOutcome[] = [];
      const notes: Array<{ shift_id: string; closed_by: string }> = [];
      const answers: PushAnswer[] = [];
      for (const r of data.results ?? []) {
        if (typeof r.mutation_id === "string" && typeof r.result === "string" && RESULTS.has(r.result)) {
          results.push({ mutation_id: r.mutation_id, result: r.result, code: r.code, message: r.message });
          const mutation = mutations.find((x) => x.mutation_id === r.mutation_id);
          const extra = r as { stale_line_ids?: unknown; moved_to_order_id?: unknown };
          if (mutation)
            answers.push({
              mutation,
              result: r.result,
              ...(typeof r.code === "string" ? { code: r.code } : {}),
              ...(Array.isArray(extra.stale_line_ids)
                ? { stale_line_ids: extra.stale_line_ids.filter((x): x is string => typeof x === "string") }
                : {}),
              ...(typeof extra.moved_to_order_id === "string"
                ? { moved_to_order_id: extra.moved_to_order_id }
                : {}),
            });
          if (r.note_required === true && (r.result === "applied" || r.result === "duplicate")) {
            const m = mutations.find((x) => x.mutation_id === r.mutation_id && x.type === "shift.close");
            const shiftId = (m?.payload as { shift_id?: unknown } | undefined)?.shift_id;
            if (m && typeof shiftId === "string") notes.push({ shift_id: shiftId, closed_by: m.actor_id });
          }
        }
      }
      if (answers.length > 0 && options.onAnswers) {
        try {
          await options.onAnswers(answers);
        } catch {
          // The outcome is applied either way; only the notice is lost.
        }
      }
      if (notes.length > 0 && options.onNoteRequired) {
        try {
          await options.onNoteRequired(notes);
        } catch {
          // The shift is closed either way; the owner sees the variance without the note.
        }
      }
      return { results, server_time: data.server_time };
    },

    async pull(cursor: number, limit: number): Promise<PullReply> {
      const data = await call(() => client.GET("/sync/pull", { params: { query: { cursor, limit } } }));
      if (typeof data.cursor !== "number") throw new TransportError("server", "pull without a cursor");
      return {
        changes: (data.changes ?? []) as Change[],
        cursor: data.cursor,
        has_more: data.has_more === true,
        server_time: data.server_time,
      };
    },

    async bootstrap(pageToken: string | null): Promise<BootstrapReply> {
      const data = await call(() =>
        client.GET("/sync/bootstrap", { params: { query: pageToken ? { page_token: pageToken } : {} } }),
      );
      if (typeof data.cursor !== "number") throw new TransportError("server", "bootstrap without a cursor");
      return {
        entities: (data.entities ?? []) as Change[],
        next_page_token: typeof data.next_page_token === "string" ? data.next_page_token : null,
        cursor: data.cursor,
      };
    },
  };
}
