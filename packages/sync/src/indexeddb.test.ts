import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import { openIndexedDbStore } from "./indexeddb";
import { storeContract } from "./store.contract";

let n = 0;
storeContract("IndexedDB (fake-indexeddb)", () =>
  openIndexedDbStore({ name: `contract-${n++}`, factory: new IDBFactory() }),
);

describe("IndexedDB specifics", () => {
  test("data and the outbox survive closing and reopening the database", async () => {
    const factory = new IDBFactory();
    const first = await openIndexedDbStore({ name: "reopen", factory });
    await first.write({
      puts: [{ table: "orders", row: { id: "o-1", total: 5000 } }],
      mutations: [{ type: "order.complete", actor_id: "a", payload: { id: "o-1" } }],
    });
    first.close();
    const second = await openIndexedDbStore({ name: "reopen", factory });
    expect(await second.get("orders", "o-1")).toEqual({ id: "o-1", total: 5000 });
    expect(await second.outboxSize()).toBe(1);
    // the counter continues instead of restarting at 1
    const [m] = await second.write({ mutations: [{ type: "order.complete", actor_id: "a", payload: {} }] });
    expect(m?.device_seq).toBe(2);
  });

  test("an app update that adds a table keeps unsynced rows and outbox (offline-sync.md section 8.4)", async () => {
    const factory = new IDBFactory();
    const old = await openIndexedDbStore({ name: "upgrade", factory, schemaVersion: 1, tables: ["orders"] });
    await old.write({
      puts: [{ table: "orders", row: { id: "o-1" } }],
      mutations: [{ type: "order.complete", actor_id: "a", payload: { id: "o-1" } }],
    });
    old.close();
    const next = await openIndexedDbStore({
      name: "upgrade",
      factory,
      schemaVersion: 2,
      tables: ["orders", "refunds"],
    });
    expect(await next.get("orders", "o-1")).toBeDefined();
    expect((await next.pendingMutations()).map((m) => m.device_seq)).toEqual([1]);
    await next.write({ puts: [{ table: "refunds", row: { id: "r-1" } }] });
    expect(await next.count("refunds")).toBe(1);
  });

  test("an old tab that is still open does not block the upgrade of a new tab", async () => {
    const factory = new IDBFactory();
    const old = await openIndexedDbStore({ name: "two-tabs", factory, schemaVersion: 1, tables: ["orders"] });
    await old.write({ puts: [{ table: "orders", row: { id: "o-1" } }] });
    // `old` is NOT closed: it is the tab that stayed open.
    const next = await openIndexedDbStore({
      name: "two-tabs",
      factory,
      schemaVersion: 2,
      tables: ["orders", "refunds"],
    });
    expect(await next.get("orders", "o-1")).toBeDefined();
    // the old tab lost the connection, so it fails loudly instead of writing silently
    await expect(old.write({ puts: [{ table: "orders", row: { id: "o-2" } }] })).rejects.toThrow();
  });

  test("reserved table names are refused", async () => {
    await expect(
      openIndexedDbStore({ name: "x", factory: new IDBFactory(), tables: ["outbox"] }),
    ).rejects.toThrow();
  });
});
