import { beforeEach, describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import { SyncEngine } from "./engine";
import { openIndexedDbStore } from "./indexeddb";
import { backoffMs, deriveStatus } from "./status";
import {
  type BootstrapReply,
  type Change,
  type PullReply,
  type PushReply,
  type SyncTransport,
  TransportError,
} from "./transport";
import type { LocalStore, Mutation, MutationOutcome, NewMutation } from "./types";

const ACTOR = "0193a6f2-0000-7000-8000-00000000a001";
const sale = (n: number): NewMutation => ({ type: "order.complete", actor_id: ACTOR, payload: { n } });

/** A server in memory: idempotent push, a change log, a paged snapshot, and switches to break it. */
class FakeServer implements SyncTransport {
  received = new Map<string, Mutation>();
  log: Change[] = [];
  pushCalls: Mutation[][] = [];
  failNext: TransportError | null = null;
  /** mutation ids to answer with something other than `applied` */
  answer = new Map<string, MutationOutcome["result"]>();
  serverTime: string | undefined;
  snapshotPages: Change[][] = [];
  bootstrapTokens: Array<string | null> = [];
  /** fail the bootstrap call number n (1-based) once */
  failBootstrapAt = 0;
  private bootstrapCalls = 0;

  private maybeFail(): void {
    if (this.failNext) {
      const e = this.failNext;
      this.failNext = null;
      throw e;
    }
  }

  async push(mutations: Mutation[]): Promise<PushReply> {
    this.maybeFail();
    this.pushCalls.push(mutations);
    const results = mutations.map((m): MutationOutcome => {
      const forced = this.answer.get(m.mutation_id);
      if (forced) return { mutation_id: m.mutation_id, result: forced };
      if (this.received.has(m.mutation_id)) return { mutation_id: m.mutation_id, result: "duplicate" };
      this.received.set(m.mutation_id, m);
      return { mutation_id: m.mutation_id, result: "applied" };
    });
    return { results, server_time: this.serverTime };
  }

  add(n: number): void {
    const seq = this.log.length + 1;
    this.log.push({ seq, entity: "product", entity_id: `p-${n}`, op: "upsert", data: { n } });
  }

  async pull(cursor: number, limit: number): Promise<PullReply> {
    this.maybeFail();
    const rest = this.log.filter((c) => (c.seq ?? 0) > cursor);
    const changes = rest.slice(0, limit);
    return {
      changes,
      cursor: changes.length ? (changes[changes.length - 1]?.seq ?? cursor) : cursor,
      has_more: rest.length > limit,
      server_time: this.serverTime,
    };
  }

  async bootstrap(pageToken: string | null): Promise<BootstrapReply> {
    this.bootstrapCalls += 1;
    if (this.failBootstrapAt === this.bootstrapCalls) throw new TransportError("offline");
    this.maybeFail();
    this.bootstrapTokens.push(pageToken);
    const i = pageToken ? Number(pageToken) : 0;
    return {
      entities: this.snapshotPages[i] ?? [],
      next_page_token: i + 1 < this.snapshotPages.length ? String(i + 1) : null,
      cursor: this.log.length,
    };
  }
}

let store: LocalStore;
let server: FakeServer;
let applied: Change[];
let clock: number;
let n = 0;

function engine(extra: Partial<ConstructorParameters<typeof SyncEngine>[0]> = {}): SyncEngine {
  return new SyncEngine({
    store,
    transport: server,
    applyChanges: async (c) => {
      applied.push(...c);
    },
    now: () => clock,
    sleep: async () => {},
    random: () => 0,
    ...extra,
  });
}

beforeEach(async () => {
  store = await openIndexedDbStore({ name: `engine-${n++}`, factory: new IDBFactory() });
  server = new FakeServer();
  applied = [];
  clock = Date.parse("2026-12-08T10:00:00Z");
});

describe("push", () => {
  test("sends the outbox oldest first, in batches of 200, and empties it", async () => {
    await store.write({ mutations: Array.from({ length: 450 }, (_, i) => sale(i)) });
    const run = await engine().syncNow();
    expect(run.ok).toBe(true);
    expect(server.pushCalls.map((c) => c.length)).toEqual([200, 200, 50]);
    expect(server.pushCalls[0]?.[0]?.device_seq).toBe(1);
    expect(await store.outboxSize()).toBe(0);
  });

  test("sending the same mutation again is a duplicate and removes it, never doubles", async () => {
    const [m] = await store.write({ mutations: [sale(1)] });
    server.received.set(m?.mutation_id ?? "", m as Mutation); // the first reply was lost on the way back
    await engine().syncNow();
    expect(server.received.size).toBe(1);
    expect(await store.outboxSize()).toBe(0);
  });

  test("a failed request changes nothing locally and the next run sends it again", async () => {
    await store.write({ mutations: [sale(1), sale(2)] });
    const e = engine();
    server.failNext = new TransportError("offline");
    const first = await e.syncNow();
    expect(first).toMatchObject({ ok: false, error: "offline" });
    expect(await store.outboxSize()).toBe(2);
    expect((await e.refresh()).kind).toBe("offline");
    expect((await e.syncNow()).ok).toBe(true);
    expect(await store.outboxSize()).toBe(0);
    expect((await e.refresh()).kind).toBe("synced");
  });

  test("rejected goes to review and stays on the device; needs_review leaves the outbox", async () => {
    const [a, b] = await store.write({ mutations: [sale(1), sale(2)] });
    server.answer.set(a?.mutation_id ?? "", "rejected");
    server.answer.set(b?.mutation_id ?? "", "needs_review");
    await engine().syncNow();
    expect(await store.outboxSize()).toBe(0);
    const rejected = await store.rejectedMutations();
    expect(rejected.map((r) => r.mutation.mutation_id)).toEqual([a?.mutation_id ?? ""]);
  });

  test("retry keeps the mutation and the run stops with a delay instead of looping", async () => {
    const [a] = await store.write({ mutations: [sale(1)] });
    server.answer.set(a?.mutation_id ?? "", "retry");
    const run = await engine().syncNow();
    expect(run).toMatchObject({ ok: false, error: "server", retryInMs: 1000 });
    expect(server.pushCalls).toHaveLength(1);
    expect(await store.outboxSize()).toBe(1);
  });

  test("a sale recorded while the push is in flight is not a stall", async () => {
    await store.write({ mutations: [sale(1)] });
    const push = server.push.bind(server);
    let once = true;
    server.push = async (ms) => {
      const reply = await push(ms);
      if (once) {
        once = false;
        await store.write({ mutations: [sale(2)] }); // the cashier keeps selling during the request
      }
      return reply;
    };
    const run = await engine().syncNow();
    expect(run).toEqual({ ok: true });
    expect(await store.outboxSize()).toBe(0);
    expect(server.received.size).toBe(2);
  });

  test("backoff grows and is capped", () => {
    const d = [1, 2, 3, 4, 8, 20].map((k) => backoffMs(k, 60_000, () => 0));
    expect(d).toEqual([1000, 2000, 4000, 8000, 60_000, 60_000]);
    expect(backoffMs(1, 60_000, () => 1)).toBe(1250);
  });

  test("Retry-After from the server wins over the backoff", async () => {
    await store.write({ mutations: [sale(1)] });
    server.failNext = new TransportError("server", "busy", 7);
    expect(await engine().syncNow()).toMatchObject({ ok: false, error: "server", retryInMs: 7000 });
  });
});

describe("pull and bootstrap", () => {
  test("first run downloads the snapshot page by page, then pulls from its cursor", async () => {
    server.add(1);
    server.add(2);
    server.snapshotPages = [
      [{ seq: 1, entity: "product", entity_id: "p-1", op: "upsert", data: {} }],
      [{ seq: 2, entity: "product", entity_id: "p-2", op: "upsert", data: {} }],
    ];
    const e = engine();
    await e.syncNow();
    expect(applied.map((c) => c.entity_id)).toEqual(["p-1", "p-2"]);
    expect(await store.getMeta("sync.cursor")).toBe(2);
    server.add(3);
    await e.syncNow();
    expect(applied.map((c) => c.entity_id)).toEqual(["p-1", "p-2", "p-3"]);
    expect(server.bootstrapTokens).toEqual([null, "1"]); // bootstrap ran once
  });

  test("a cut snapshot resumes at the page it stopped on, not from the start", async () => {
    server.snapshotPages = [
      [{ seq: 1, entity: "product", entity_id: "p-1", op: "upsert", data: {} }],
      [{ seq: 2, entity: "product", entity_id: "p-2", op: "upsert", data: {} }],
    ];
    server.failBootstrapAt = 2;
    const e = engine();
    expect(await e.syncNow()).toMatchObject({ ok: false, error: "offline" });
    expect(await store.getMeta("sync.cursor")).toBeUndefined();
    await e.syncNow();
    expect(server.bootstrapTokens).toEqual([null, "1"]);
    expect(await store.getMeta("sync.cursor")).toBe(0);
  });

  test("a snapshot that took time still pulls what changed while it downloaded", async () => {
    server.snapshotPages = [[], []];
    const e = engine({
      transport: {
        push: (m) => server.push(m),
        pull: (c, l) => server.pull(c, l),
        bootstrap: async (t) => {
          const r = await server.bootstrap(t);
          if (t === null) server.add(1); // a change lands after page 1 was cut
          return { ...r, cursor: t === null ? 0 : server.log.length };
        },
      },
    });
    await e.syncNow();
    expect(applied.map((c) => c.entity_id)).toEqual(["p-1"]);
  });

  test("pull pages with has_more and moves the cursor only after the changes are applied", async () => {
    await store.setMeta("sync.cursor", 0);
    for (let i = 1; i <= 1200; i++) server.add(i);
    await engine().syncNow();
    expect(applied).toHaveLength(1200);
    expect(await store.getMeta("sync.cursor")).toBe(1200);
  });

  test("when applying fails the cursor stays, so nothing is skipped", async () => {
    await store.setMeta("sync.cursor", 0);
    server.add(1);
    const e = engine({
      applyChanges: async () => {
        throw new Error("disk full");
      },
    });
    await expect(e.syncNow()).rejects.toThrow("disk full");
    expect(await store.getMeta("sync.cursor")).toBe(0);
  });

  test("a revoked device can still push, but pull is refused and the status says so", async () => {
    await store.setMeta("sync.cursor", 0);
    await store.write({ mutations: [sale(1)] });
    const e = engine({
      transport: {
        push: (m) => server.push(m),
        pull: async () => {
          throw new TransportError("auth", "HTTP 401");
        },
        bootstrap: (t) => server.bootstrap(t),
      },
    });
    expect(await e.syncNow()).toMatchObject({ ok: false, error: "auth" });
    expect(await store.outboxSize()).toBe(0);
    const s = await e.refresh();
    expect(s.deviceRejected).toBe(true);
    expect(s.kind).toBe("synced");
  });
});

describe("indicator (CORE-33 rule 2)", () => {
  const base = {
    pending: 0,
    oldestPendingMs: null,
    needsReview: 0,
    online: true,
    onlineSinceMs: 0,
    syncing: false,
    lastSyncAt: null,
    lastError: null,
    deviceRejected: false,
    dataLost: false,
    clockSkewMs: 0,
    nowMs: 10 * 60_000,
  } as const;

  test("Synced, Pending with the count, Offline", () => {
    expect(deriveStatus(base).kind).toBe("synced");
    expect(deriveStatus({ ...base, pending: 3 })).toMatchObject({ kind: "pending", pending: 3 });
    expect(deriveStatus({ ...base, pending: 3, online: false })).toMatchObject({
      kind: "offline",
      pending: 3,
    });
  });

  test("warns when pending for more than 5 minutes while online, not exactly at 5", () => {
    const at = (age: number) => deriveStatus({ ...base, pending: 1, oldestPendingMs: base.nowMs - age });
    expect(at(5 * 60_000).stalled).toBe(false);
    expect(at(5 * 60_000 + 1).stalled).toBe(true);
  });

  test("no warning while offline, and the 5 minutes count from when the device came online", () => {
    const old = { ...base, pending: 1, oldestPendingMs: 0 };
    expect(deriveStatus({ ...old, online: false }).stalled).toBe(false);
    expect(deriveStatus({ ...old, onlineSinceMs: base.nowMs - 60_000 }).stalled).toBe(false);
    expect(deriveStatus({ ...old, onlineSinceMs: base.nowMs - 6 * 60_000 }).stalled).toBe(true);
  });

  test("a sale waiting more than 24 hours raises the stale-queue warning, online or offline, not exactly at 24", () => {
    const day = 24 * 3_600_000;
    const now = 3 * day;
    const at = (age: number, over: object = {}) =>
      deriveStatus({ ...base, pending: 1, oldestPendingMs: now - age, nowMs: now, ...over });
    expect(at(day).staleQueue).toBe(false);
    expect(at(day + 1).staleQueue).toBe(true);
    expect(at(day + 1, { online: false }).staleQueue).toBe(true);
    expect(at(day + 1).oldestPendingMs).toBe(now - day - 1);
  });

  test("no stale warning with an empty outbox, and the limit can be set", () => {
    const now = 3 * 24 * 3_600_000;
    expect(deriveStatus({ ...base, pending: 0, oldestPendingMs: 0, nowMs: now }).staleQueue).toBe(false);
    const input = { ...base, pending: 1, oldestPendingMs: now - 2 * 3_600_000, nowMs: now };
    expect(deriveStatus(input).staleQueue).toBe(false);
    const limits = { stallAfterMs: 1, clockWarnMs: 1, staleAfterMs: 3_600_000 };
    expect(deriveStatus(input, limits).staleQueue).toBe(true);
  });

  test("clock warning above 10 minutes either way", () => {
    expect(deriveStatus({ ...base, clockSkewMs: 10 * 60_000 }).clockWarning).toBe(false);
    expect(deriveStatus({ ...base, clockSkewMs: -(10 * 60_000 + 1) }).clockWarning).toBe(true);
  });

  test("the engine counts the outbox and tells subscribers", async () => {
    const e = engine();
    const seen: string[] = [];
    e.subscribe((s) => seen.push(`${s.kind}:${s.pending}`));
    await e.write({ mutations: [sale(1), sale(2)] });
    await e.refresh();
    expect(seen.at(-1)).toBe("pending:2");
    await e.syncNow();
    expect(seen.at(-1)).toBe("synced:0");
  });
});

describe("leaving (CORE-33 rule 3)", () => {
  test("online with data waiting: sends it first, then may leave", async () => {
    await store.write({ mutations: [sale(1)] });
    expect(await engine().canLeave()).toEqual({ ok: true, needsReview: 0 });
  });

  test("offline with data waiting: refused, with the count, and nothing is deleted", async () => {
    await store.write({ mutations: [sale(1), sale(2)] });
    server.failNext = new TransportError("offline");
    expect(await engine().canLeave()).toEqual({ ok: false, reason: "offline", pending: 2 });
    expect(await store.outboxSize()).toBe(2);
  });

  test("online but the server keeps saying retry: refused as pending", async () => {
    const [a] = await store.write({ mutations: [sale(1)] });
    server.answer.set(a?.mutation_id ?? "", "retry");
    expect(await engine().canLeave()).toEqual({ ok: false, reason: "pending", pending: 1 });
  });

  test("rejected mutations stay on the device and do not block leaving, but are counted", async () => {
    const [a] = await store.write({ mutations: [sale(1)] });
    server.answer.set(a?.mutation_id ?? "", "rejected");
    expect(await engine().canLeave()).toEqual({ ok: true, needsReview: 1 });
    expect(await store.rejectedMutations()).toHaveLength(1);
  });
});

describe("clock (offline-sync.md section 7)", () => {
  test("learns the skew from server_time and sends corrected created_at; the stored one is untouched", async () => {
    await store.write({ mutations: [{ ...sale(1), created_at: new Date(clock).toISOString() }] });
    server.serverTime = new Date(clock + 12 * 60_000).toISOString(); // device is 12 minutes slow
    const e = engine();
    await e.syncNow(); // the first push has no skew yet and teaches it
    expect(await store.getMeta("sync.clock_skew_ms")).toBe(12 * 60_000);
    expect((await e.refresh()).clockWarning).toBe(true);

    const [m] = await store.write({ mutations: [{ ...sale(2), created_at: new Date(clock).toISOString() }] });
    await e.syncNow();
    const sent = server.received.get(m?.mutation_id ?? "");
    expect(sent?.created_at).toBe(new Date(clock + 12 * 60_000).toISOString());
    expect(clock).toBe(Date.parse("2026-12-08T10:00:00Z"));
  });
});

describe("lost database (decision on #12)", () => {
  test("says so, forgets the cursor, and downloads the snapshot again", async () => {
    server.add(1);
    server.snapshotPages = [[{ seq: 1, entity: "product", entity_id: "p-1", op: "upsert", data: {} }]];
    const e = engine();
    await e.syncNow();
    applied = [];
    await e.reportDatabaseLost();
    expect((await e.refresh()).dataLost).toBe(true);
    await e.syncNow();
    expect(applied.map((c) => c.entity_id)).toEqual(["p-1"]);
    expect((await e.refresh()).dataLost).toBe(true); // stays until the user has read it
    await e.acknowledgeDataLost();
    expect((await e.refresh()).dataLost).toBe(false);
  });
});

describe("rebootstrap (a device bootstrapped by an older app version)", () => {
  test("downloads the snapshot again, says nothing to the user, and keeps the unsent sales", async () => {
    server.add(1);
    server.snapshotPages = [[{ seq: 1, entity: "product", entity_id: "p-1", op: "upsert", data: {} }]];
    const e = engine();
    expect(await e.hasBootstrapped()).toBe(false);
    await e.syncNow();
    expect(await e.hasBootstrapped()).toBe(true);
    applied = [];
    await e.rebootstrap();
    expect(await e.hasBootstrapped()).toBe(false);
    await e.syncNow();
    expect(applied.map((c) => c.entity_id)).toEqual(["p-1"]);
    expect(await e.hasBootstrapped()).toBe(true);
    expect((await e.refresh()).dataLost).toBe(false);
  });

  // The snapshot holds only what is alive now, so a removal since the last sync is not in it. The pull has to
  // continue from the cursor the device had before, not from the one of the new snapshot.
  test("a person removed and a product archived since the last sync still arrive", async () => {
    server.add(1); // seq 1: product p-1 exists
    server.snapshotPages = [[{ seq: 1, entity: "product", entity_id: "p-1", op: "upsert", data: {} }]];
    const e = engine();
    await e.syncNow(); // the device is at cursor 1
    server.log.push({ seq: 2, entity: "staff", entity_id: "s-1", op: "archive" });
    server.log.push({ seq: 3, entity: "product", entity_id: "p-1", op: "archive" });
    server.snapshotPages = [[]]; // a new snapshot (cursor 3) has neither of them any more
    applied = [];
    await e.rebootstrap();
    await e.syncNow();
    expect(applied.map((c) => `${c.entity}:${c.entity_id}:${c.op}`)).toEqual([
      "staff:s-1:archive",
      "product:p-1:archive",
    ]);
  });

  test("a download cut in the middle continues from the old cursor too", async () => {
    server.add(1);
    const e = engine();
    await e.syncNow(); // cursor 1
    server.log.push({ seq: 2, entity: "staff", entity_id: "s-1", op: "archive" });
    server.snapshotPages = [[], []];
    await e.rebootstrap();
    server.failBootstrapAt = 2; // the second page fails
    await e.syncNow();
    applied = [];
    await e.syncNow();
    expect(applied.map((c) => `${c.entity}:${c.entity_id}:${c.op}`)).toEqual(["staff:s-1:archive"]);
  });

  test("with no snapshot committed yet it does nothing", async () => {
    const e = engine();
    await e.rebootstrap();
    expect(await e.hasBootstrapped()).toBe(false);
  });
});

describe("background loop", () => {
  // The loop runs on its own timers, so wait for the state it must reach instead of a fixed pause:
  // a fixed 10 ms flaked when the machine was busy.
  async function until(cond: () => boolean | Promise<boolean>, what: string): Promise<void> {
    for (let i = 0; i < 400; i++) {
      if (await cond()) return;
      await Bun.sleep(5);
    }
    throw new Error(`timed out waiting for: ${what}`);
  }

  test("pushes soon after a write, and again after coming back online", async () => {
    const waits: number[] = [];
    let release: () => void = () => {};
    const e = engine({
      idleMs: 30_000,
      sleep: (ms) => {
        waits.push(ms);
        return new Promise<void>((r) => {
          release = r;
        });
      },
    });
    e.start();
    await until(() => waits.length === 1, "first run done, now idle");
    expect(waits).toEqual([30_000]);
    await e.write({ mutations: [sale(1)] }); // wakes the loop without waiting 30 s
    await until(async () => (await store.outboxSize()) === 0 && waits.length >= 2, "pushed after the write");
    server.failNext = new TransportError("offline");
    await e.write({ mutations: [sale(2)] });
    await until(async () => (await e.refresh()).kind === "offline", "offline after a failed push");
    expect(await store.outboxSize()).toBe(1);
    e.setOnline(true);
    await until(async () => (await store.outboxSize()) === 0, "pushed after coming back online");
    e.stop();
    release();
  });
});
