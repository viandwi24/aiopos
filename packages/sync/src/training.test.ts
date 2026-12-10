import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import { openIndexedDbStore } from "./indexeddb";
import { copyForTraining, deleteIndexedDbStore } from "./training";

const TABLES = ["products", "orders"];
const open = (factory: IDBFactory, name: string) => openIndexedDbStore({ name, tables: TABLES, factory });

describe("training copy", () => {
  test("copies listed tables and meta; the source is only read", async () => {
    const factory = new IDBFactory();
    const real = await open(factory, "real");
    const practice = await open(factory, "practice");
    await real.write({
      puts: [
        { table: "products", row: { id: "p1", name: "Kopi" } },
        { table: "orders", row: { id: "o1" } },
      ],
      mutations: [{ type: "order.complete", payload: {} as never, actor_id: "a" }],
    });
    await real.setMeta("device", { outlet_code: "KMG" });
    await real.setMeta("device.token", "secret");
    await real.setMeta("sync.cursor", 42);

    const before = await real.outboxSize();
    const r = await copyForTraining(real, practice, {
      tables: ["products"],
      meta: { device: (v) => ({ ...(v as object), outlet_code: "LAT" }), missing: (v) => v },
    });

    expect(r.rows).toBe(1);
    expect(await practice.list("products")).toEqual([{ id: "p1", name: "Kopi" }]);
    expect(await practice.count("orders")).toBe(0);
    expect(await practice.getMeta("device")).toEqual({ outlet_code: "LAT" });
    expect(await practice.getMeta("device.token")).toBeUndefined();
    expect(await practice.getMeta("sync.cursor")).toBeUndefined();
    expect(await practice.outboxSize()).toBe(0);
    expect(await real.getMeta("device")).toEqual({ outlet_code: "KMG" });
    expect(await real.outboxSize()).toBe(before);
    real.close();
    practice.close();
  });

  test("a practice write never lands in the real outbox", async () => {
    const factory = new IDBFactory();
    const real = await open(factory, "real");
    const practice = await open(factory, "practice");
    await practice.write({
      puts: [{ table: "orders", row: { id: "o9" } }],
      mutations: [{ type: "order.complete", payload: {} as never, actor_id: "a" }],
    });
    expect(await practice.outboxSize()).toBe(1);
    expect(await real.outboxSize()).toBe(0);
    expect(await real.count("orders")).toBe(0);
    real.close();
    practice.close();
  });

  test("deleting the practice database leaves the real one alone", async () => {
    const factory = new IDBFactory();
    const real = await open(factory, "real");
    await real.write({ puts: [{ table: "products", row: { id: "p1" } }] });
    const practice = await open(factory, "practice");
    await practice.write({ puts: [{ table: "products", row: { id: "x" } }] });
    practice.close();
    await deleteIndexedDbStore("practice", factory);
    const again = await open(factory, "practice");
    expect(await again.count("products")).toBe(0);
    expect(await real.count("products")).toBe(1);
    await deleteIndexedDbStore("never-existed", factory);
    real.close();
    again.close();
  });
});
