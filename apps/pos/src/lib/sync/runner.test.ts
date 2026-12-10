import { describe, expect, test } from "bun:test";
import { type Change, type LocalStore, type SyncTransport, TransportError } from "@pos/sync";
import { IDBFactory } from "fake-indexeddb";
import { IDENTITY } from "../cashier/fixtures";
import { META } from "../cashier/repository";
import { STAFF_TABLE } from "../cashier/staff";
import { openCashierStore } from "../cashier/store";
import { deviceState } from "../device/storage";
import { MODULE_DATA_VERSION } from "../modules/module-tables";
import { createSyncRunner, META_DATA_VERSION, META_SETTINGS_REBOOTSTRAP, SyncRunner } from "./runner";

const S1 = "0193a6f2-8000-7000-8000-000000000031";
const CAT = "0193a6f2-8000-7000-8000-000000000001";

const changes: Change[] = [
  {
    seq: 1,
    entity: "category",
    entity_id: CAT,
    op: "upsert",
    data: { id: CAT, name: "Minuman", sort: 0, archived: false },
  },
  {
    seq: 2,
    entity: "staff",
    entity_id: S1,
    op: "upsert",
    data: {
      id: S1,
      display_name: "Sari",
      role: "cashier",
      pin_hash: "$argon2id$x",
      pin_length: 4,
      permissions: [],
      discount_limit_bp: 0,
    },
  },
];

function fakeTransport(over: Partial<SyncTransport> = {}): SyncTransport & { calls: string[] } {
  const calls: string[] = [];
  return {
    calls,
    push: async () => {
      calls.push("push");
      return { results: [] };
    },
    pull: async () => {
      calls.push("pull");
      return { changes: [], cursor: 2, has_more: false };
    },
    bootstrap: async () => {
      calls.push("bootstrap");
      return { entities: changes, next_page_token: null, cursor: 2 };
    },
    ...over,
  };
}

async function paired(): Promise<LocalStore> {
  const store = await openCashierStore(new IDBFactory());
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.token, "tok");
  return store;
}

const settingsChangeRow: Change = {
  seq: 3,
  entity: "settings",
  entity_id: "0193a6f2-8000-7000-8000-0000000000aa",
  op: "upsert",
  data: { tax_rate_bp: 1100, service_charge_bp: 0, rounding_mode: "none", rounding_unit: 1 },
};

/** A run of the loop long enough for the first sync, then stop it. */
async function startAndStop(r: SyncRunner): Promise<void> {
  r.start();
  await new Promise((resolve) => setTimeout(resolve, 50));
  r.stop();
}

describe("SyncRunner and a tablet without settings (#145)", () => {
  test("a tablet that has a cursor but no settings downloads the snapshot again, once", async () => {
    const store = await paired();
    await store.setMeta("sync.cursor", 4); // bootstrapped by the version that threw the settings away
    const t = fakeTransport({
      bootstrap: async () => {
        t.calls.push("bootstrap");
        return { entities: [settingsChangeRow], next_page_token: null, cursor: 4 };
      },
    });
    const r = new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => {} });
    await startAndStop(r);
    expect(t.calls.filter((c) => c === "bootstrap")).toHaveLength(1);
    expect((await store.getMeta<{ tax_rate_bp: number }>(META.settings))?.tax_rate_bp).toBe(1100);
    expect(await store.getMeta(META_SETTINGS_REBOOTSTRAP)).toBe(true);
  });

  test("it asks only once, also when the server has no settings", async () => {
    const store = await paired();
    await store.setMeta("sync.cursor", 4);
    const t = fakeTransport({
      bootstrap: async () => {
        t.calls.push("bootstrap");
        return { entities: [], next_page_token: null, cursor: 4 };
      },
    });
    await startAndStop(new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => {} }));
    await startAndStop(new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => {} }));
    expect(t.calls.filter((c) => c === "bootstrap")).toHaveLength(1);
  });

  test("a tablet with settings is left alone, and so is one that was never synced", async () => {
    const withSettings = await paired();
    await withSettings.setMeta("sync.cursor", 4);
    await withSettings.setMeta(META.settings, { tax_rate_bp: 1100 });
    await withSettings.setMeta(META_DATA_VERSION, MODULE_DATA_VERSION);
    const t1 = fakeTransport();
    await startAndStop(
      new SyncRunner({ store: withSettings, transport: t1, onChanged: () => {}, onRevoked: () => {} }),
    );
    expect(t1.calls).not.toContain("bootstrap");

    const fresh = await paired();
    const t2 = fakeTransport();
    await startAndStop(
      new SyncRunner({ store: fresh, transport: t2, onChanged: () => {}, onRevoked: () => {} }),
    );
    expect(t2.calls.filter((c) => c === "bootstrap")).toHaveLength(1);
    expect(await fresh.getMeta(META_SETTINGS_REBOOTSTRAP)).toBeUndefined();
  });

  test("a tablet paired before modules existed asks for the snapshot once, whatever its settings", async () => {
    const store = await paired();
    await store.setMeta("sync.cursor", 4);
    await store.setMeta(META.settings, { tax_rate_bp: 1100 }); // has settings, but no module tables filled
    const t = fakeTransport({
      bootstrap: async () => {
        t.calls.push("bootstrap");
        return { entities: [], next_page_token: null, cursor: 4 };
      },
    });
    await startAndStop(new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => {} }));
    await startAndStop(new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => {} }));
    expect(t.calls.filter((c) => c === "bootstrap")).toHaveLength(1);
    expect(await store.getMeta(META_DATA_VERSION)).toBe(MODULE_DATA_VERSION);
  });

  test("a fresh install stores the data version, so it does not download the snapshot twice", async () => {
    const store = await paired();
    const t = fakeTransport();
    await startAndStop(new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => {} }));
    expect(await store.getMeta(META_DATA_VERSION)).toBe(MODULE_DATA_VERSION);
  });

  test("a person removed and a category archived since the last sync still reach the tablet", async () => {
    const store = await paired();
    const first = fakeTransport(); // snapshot with Sari and the category, cursor 2; no settings
    await startAndStop(new SyncRunner({ store, transport: first, onChanged: () => {}, onRevoked: () => {} }));
    expect(await store.count(STAFF_TABLE)).toBe(1);

    // Later: the new app asks for the snapshot again. It holds neither of them any more (it has only what is
    // alive), and they are gone only in the changes after cursor 2.
    const pulledFrom: number[] = [];
    const later = fakeTransport({
      bootstrap: async () => ({ entities: [settingsChangeRow], next_page_token: null, cursor: 5 }),
      pull: async (cursor) => {
        pulledFrom.push(cursor);
        return cursor <= 2
          ? {
              changes: [
                { seq: 3, entity: "staff", entity_id: S1, op: "archive" },
                { seq: 4, entity: "category", entity_id: CAT, op: "archive" },
              ],
              cursor: 4,
              has_more: false,
            }
          : { changes: [], cursor, has_more: false };
      },
    });
    await startAndStop(new SyncRunner({ store, transport: later, onChanged: () => {}, onRevoked: () => {} }));
    expect(pulledFrom[0]).toBe(2); // from the old cursor, not from the snapshot's 5
    const staff = await store.get<{ id: string; archived_at?: string | null; pin_hash: string }>(
      STAFF_TABLE,
      S1,
    );
    expect(Boolean(staff?.archived_at) || staff?.pin_hash === "").toBe(true);
    expect(
      Boolean((await store.get<{ id: string; archived_at?: string }>("categories", CAT))?.archived_at),
    ).toBe(true);
  });

  test("the unsent sales stay in the outbox while the snapshot is downloaded again", async () => {
    const store = await paired();
    await store.setMeta("sync.cursor", 4);
    await store.write({
      puts: [{ table: "orders", row: { id: "o1" } }],
      mutations: [{ type: "order.complete", actor_id: S1, payload: {} }],
    });
    const t = fakeTransport({
      push: async () => {
        throw new TransportError("server", "down");
      },
    });
    await startAndStop(new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => {} }));
    expect(await store.outboxSize()).toBe(1);
  });
});

describe("SyncRunner", () => {
  test("the first run downloads the snapshot into the local tables and tells the screen", async () => {
    const store = await paired();
    let changed = 0;
    const t = fakeTransport();
    const r = new SyncRunner({ store, transport: t, onChanged: () => void changed++, onRevoked: () => {} });
    expect(await r.engine.syncNow()).toEqual({ ok: true });
    expect(t.calls).toEqual(["bootstrap", "pull"]);
    expect(changed).toBe(1);
    expect(await store.count("categories")).toBe(1);
    expect(await store.count(STAFF_TABLE)).toBe(1);
  });

  test("a pull with nothing new does not bother the screen", async () => {
    const store = await paired();
    let changed = 0;
    const r = new SyncRunner({
      store,
      transport: fakeTransport(),
      onChanged: () => void changed++,
      onRevoked: () => {},
    });
    await r.engine.syncNow();
    await r.engine.syncNow();
    expect(changed).toBe(1);
  });

  test("a refused token marks the device revoked, stops, and tells the screen once", async () => {
    const store = await paired();
    let revoked = 0;
    const t = fakeTransport({
      pull: async () => {
        throw new TransportError("auth", "HTTP 401");
      },
    });
    const r = new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => void revoked++ });
    const run = await r.engine.syncNow();
    expect(run).toMatchObject({ ok: false, error: "auth" });
    expect(await deviceState(store)).toBe("revoked");
    await r.engine.syncNow().catch(() => {});
    expect(revoked).toBe(1);
  });

  test("unsent sales stay in the outbox after a revoke", async () => {
    const store = await paired();
    await store.write({
      puts: [{ table: "orders", row: { id: "o1" } }],
      mutations: [{ type: "order.complete", actor_id: S1, payload: {} }],
    });
    const t = fakeTransport({
      push: async () => {
        throw new TransportError("auth", "HTTP 401");
      },
    });
    const r = new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => {} });
    await r.engine.syncNow();
    expect(await store.outboxSize()).toBe(1);
    expect(await deviceState(store)).toBe("revoked");
  });

  test("a screen callback that throws does not stop sync", async () => {
    const store = await paired();
    const r = new SyncRunner({
      store,
      transport: fakeTransport(),
      onChanged: () => {
        throw new Error("screen");
      },
      onRevoked: () => {},
    });
    expect(await r.engine.syncNow()).toEqual({ ok: true });
  });

  test("a sale pushed after payment: the outbox is sent and emptied", async () => {
    const store = await paired();
    const [m] = await store.write({
      puts: [{ table: "orders", row: { id: "o1" } }],
      mutations: [{ type: "order.complete", actor_id: S1, payload: {} }],
    });
    const sent: string[] = [];
    const t = fakeTransport({
      push: async (ms) => {
        sent.push(...ms.map((x) => x.type));
        return { results: ms.map((x) => ({ mutation_id: x.mutation_id, result: "applied" as const })) };
      },
    });
    const r = new SyncRunner({ store, transport: t, onChanged: () => {}, onRevoked: () => {} });
    await r.engine.syncNow();
    expect(sent).toEqual(["order.complete"]);
    expect(m.mutation_id).toBeTruthy();
    expect(await store.outboxSize()).toBe(0);
  });
});

describe("createSyncRunner", () => {
  const opts = (store: LocalStore) => ({ store, onChanged: () => {}, onRevoked: () => {} });

  test("a paired device with a token gets a runner", async () => {
    const store = await paired();
    expect(await createSyncRunner(opts(store), () => fakeTransport())).not.toBeNull();
  });

  test("no runner for an unpaired, a tokenless or a revoked device", async () => {
    const empty = await openCashierStore(new IDBFactory());
    expect(await createSyncRunner(opts(empty), () => fakeTransport())).toBeNull();

    const noToken = await openCashierStore(new IDBFactory());
    await noToken.setMeta(META.device, IDENTITY);
    expect(await createSyncRunner(opts(noToken), () => fakeTransport())).toBeNull();

    const revoked = await paired();
    await revoked.setMeta(META.revoked, "2026-12-09T00:00:00Z");
    expect(await createSyncRunner(opts(revoked), () => fakeTransport())).toBeNull();
  });
});
