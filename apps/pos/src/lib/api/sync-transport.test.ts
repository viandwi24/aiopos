import { describe, expect, test } from "bun:test";
import { TransportError } from "@pos/sync";
import { makeSyncTransport } from "./sync-transport";

const BASE = "https://api.example.test/v1";

function transport(
  handler: (req: Request) => Response | Promise<Response>,
  token: string | null = "tok-abc",
) {
  const seen: Request[] = [];
  const t = makeSyncTransport({
    baseUrl: BASE,
    readToken: async () => token ?? undefined,
    fetch: (async (req: Request) => {
      seen.push(req);
      return handler(req);
    }) as unknown as typeof fetch,
  });
  return { t, seen };
}
const json = (body: unknown, init: ResponseInit = {}) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: { "content-type": "application/json" },
    ...init,
  });

const M = {
  mutation_id: "0193a6f2-7000-7000-8000-000000000001",
  device_seq: 1,
  type: "order.complete" as const,
  created_at: "2026-12-09T05:00:00.000Z",
  actor_id: "0193a6f2-7000-7000-8000-000000000002",
  payload: {},
};

describe("requests", () => {
  test("every call carries the device token as a bearer", async () => {
    const { t, seen } = transport(() => json({ changes: [], cursor: 7, has_more: false }));
    await t.pull(3, 100);
    expect(seen[0].headers.get("Authorization")).toBe("Bearer tok-abc");
    expect(seen[0].url).toBe(`${BASE}/sync/pull?cursor=3&limit=100`);
  });

  test("bootstrap sends the page token only when there is one", async () => {
    const { t, seen } = transport(() => json({ entities: [], next_page_token: null, cursor: 5 }));
    await t.bootstrap(null);
    await t.bootstrap("abc");
    expect(seen[0].url).toBe(`${BASE}/sync/bootstrap`);
    expect(seen[1].url).toBe(`${BASE}/sync/bootstrap?page_token=abc`);
  });

  test("push posts the mutations and returns the outcomes", async () => {
    const { t, seen } = transport(async (req) => {
      expect(await req.json()).toEqual({ mutations: [M] });
      return json({
        server_time: "2026-12-09T05:00:01Z",
        results: [{ mutation_id: M.mutation_id, result: "applied" }],
      });
    });
    const r = await t.push([M]);
    expect(seen[0].method).toBe("POST");
    expect(r.results).toEqual([
      { mutation_id: M.mutation_id, result: "applied", code: undefined, message: undefined },
    ]);
    expect(r.server_time).toBe("2026-12-09T05:00:01Z");
  });

  test("the token is read on each call, so a new pairing is used at once", async () => {
    let token = "first";
    const seen: string[] = [];
    const t = makeSyncTransport({
      baseUrl: BASE,
      readToken: async () => token,
      fetch: (async (req: Request) => {
        seen.push(req.headers.get("Authorization") ?? "");
        return json({ changes: [], cursor: 1, has_more: false });
      }) as unknown as typeof fetch,
    });
    await t.pull(0, 10);
    token = "second";
    await t.pull(0, 10);
    expect(seen).toEqual(["Bearer first", "Bearer second"]);
  });
});

describe("replies", () => {
  test("pull and bootstrap pass changes, cursor and paging through", async () => {
    const change = { seq: 1, entity: "category", entity_id: "x", op: "upsert" as const, data: { name: "A" } };
    const { t } = transport((req) =>
      req.url.includes("/pull")
        ? json({ changes: [change], cursor: 9, has_more: true, server_time: "2026-12-09T05:00:00Z" })
        : json({ entities: [change], next_page_token: "next", cursor: 4 }),
    );
    expect(await t.pull(0, 10)).toEqual({
      changes: [change],
      cursor: 9,
      has_more: true,
      server_time: "2026-12-09T05:00:00Z",
    });
    expect(await t.bootstrap(null)).toEqual({ entities: [change], next_page_token: "next", cursor: 4 });
  });

  test("results the contract does not know are dropped, not passed on as something else", async () => {
    const { t } = transport(() =>
      json({
        results: [
          { mutation_id: "a", result: "weird" },
          { result: "applied" },
          { mutation_id: "b", result: "retry" },
        ],
      }),
    );
    expect((await t.push([M])).results.map((r) => r.mutation_id)).toEqual(["b"]);
  });
});

describe("failures", () => {
  const kind = (p: Promise<unknown>) =>
    p.then(
      () => "ok",
      (e) => (e instanceof TransportError ? e.kind : `other:${String(e)}`),
    );

  test("no network is offline", async () => {
    const { t } = transport(() => {
      throw new TypeError("Failed to fetch");
    });
    expect(await kind(t.pull(0, 10))).toBe("offline");
  });

  test("401 and 403 mean the device is not accepted", async () => {
    expect(await kind(transport(() => new Response(null, { status: 401 })).t.pull(0, 10))).toBe("auth");
    expect(await kind(transport(() => new Response(null, { status: 403 })).t.push([M]))).toBe("auth");
  });

  test("5xx and 429 are server trouble, with Retry-After", async () => {
    expect(await kind(transport(() => new Response(null, { status: 503 })).t.pull(0, 10))).toBe("server");
    const { t } = transport(() => new Response(null, { status: 429, headers: { "Retry-After": "12" } }));
    const e = await t.pull(0, 10).catch((x) => x);
    expect(e).toBeInstanceOf(TransportError);
    expect(e.kind).toBe("server");
    expect(e.retryAfter).toBe(12);
  });

  test("another 4xx is rejected", async () => {
    expect(await kind(transport(() => json({}, { status: 422 })).t.push([M]))).toBe("rejected");
  });

  test("a reply without a cursor is a server problem, not a crash", async () => {
    expect(await kind(transport(() => json({ changes: [] })).t.pull(0, 10))).toBe("server");
  });

  test("a device without a token is told it is not accepted, and nothing is sent", async () => {
    const { t, seen } = transport(() => json({}), null);
    expect(await kind(t.pull(0, 10))).toBe("auth");
    expect(seen.length).toBe(0);
  });

  test("a call with no answer for too long is offline", async () => {
    const t = makeSyncTransport({
      baseUrl: BASE,
      readToken: async () => "t",
      timeoutMs: 20,
      fetch: ((req: Request) =>
        new Promise((_, reject) =>
          req.signal.addEventListener("abort", () => reject(new DOMException("x", "AbortError"))),
        )) as unknown as typeof fetch,
    });
    expect(await kind(t.pull(0, 10))).toBe("offline");
  });
});

describe("shift note request (CORE-27 rule 3)", () => {
  test("note_required on an applied shift.close is reported with the shift and the closer", async () => {
    const seenNotes: unknown[] = [];
    const close = { ...M, type: "shift.close" as const, payload: { shift_id: "s1", counted_cash: 100 } };
    const t = makeSyncTransport({
      baseUrl: BASE,
      readToken: async () => "tok",
      fetch: (async () =>
        json({
          results: [{ mutation_id: M.mutation_id, result: "applied", note_required: true }],
          server_time: "2026-12-09T05:00:00Z",
        })) as unknown as typeof fetch,
      onNoteRequired: (r) => {
        seenNotes.push(...r);
      },
    });
    const reply = await t.push([close]);
    expect(reply.results[0].result).toBe("applied");
    expect(seenNotes).toEqual([{ shift_id: "s1", closed_by: M.actor_id }]);
  });

  test("a rejected close asks for nothing", async () => {
    let called = false;
    const t = makeSyncTransport({
      baseUrl: BASE,
      readToken: async () => "tok",
      fetch: (async () =>
        json({
          results: [{ mutation_id: M.mutation_id, result: "rejected", note_required: true }],
        })) as unknown as typeof fetch,
      onNoteRequired: () => {
        called = true;
      },
    });
    await t.push([{ ...M, type: "shift.close" as const, payload: { shift_id: "s1" } }]);
    expect(called).toBe(false);
  });
});
