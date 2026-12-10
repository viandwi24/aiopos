// The rules every LocalStore must keep. IndexedDB runs them in bun (fake-indexeddb) and in headless
// Chromium; the SQLite store on Android will run the same list.
import { beforeEach, describe, expect, test } from "bun:test";
import type { LocalStore, NewMutation } from "./types";

const ACTOR = "0193a6f2-0000-7000-8000-00000000a001";

const mutation = (n: number): NewMutation => ({
  type: "order.complete",
  actor_id: ACTOR,
  payload: { order_id: `o-${n}`, total: n * 1000 },
});

export function storeContract(name: string, open: () => Promise<LocalStore>): void {
  describe(`LocalStore contract: ${name}`, () => {
    let store: LocalStore;
    beforeEach(async () => {
      store = await open();
    });

    test("a row and its mutation are written together", async () => {
      const queued = await store.write({
        puts: [{ table: "orders", row: { id: "o-1", total: 12500 } }],
        mutations: [mutation(1)],
      });
      expect(queued).toHaveLength(1);
      expect(await store.get("orders", "o-1")).toEqual({ id: "o-1", total: 12500 });
      const pending = await store.pendingMutations();
      expect(pending).toHaveLength(1);
      expect(pending[0]?.mutation_id).toBe(queued[0]?.mutation_id ?? "");
    });

    test("mutation ids are UUIDv7 and device_seq counts 1, 2, 3 across writes", async () => {
      await store.write({ mutations: [mutation(1), mutation(2)] });
      await store.write({ mutations: [mutation(3)] });
      const pending = await store.pendingMutations();
      expect(pending.map((m) => m.device_seq)).toEqual([1, 2, 3]);
      for (const m of pending) expect(m.mutation_id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7/);
      expect(new Set(pending.map((m) => m.mutation_id)).size).toBe(3);
    });

    test("concurrent writes never share a device_seq", async () => {
      await Promise.all(Array.from({ length: 25 }, (_, i) => store.write({ mutations: [mutation(i)] })));
      const seqs = (await store.pendingMutations(100)).map((m) => m.device_seq);
      expect(seqs).toEqual(Array.from({ length: 25 }, (_, i) => i + 1));
    });

    test("a failing write leaves nothing behind (no half-written data, no used device_seq)", async () => {
      await store.write({ mutations: [mutation(1)] });
      const bad = store.write({
        puts: [
          { table: "orders", row: { id: "o-2" } },
          { table: "orders", row: {} as never },
        ],
        mutations: [mutation(2)],
      });
      await expect(bad).rejects.toBeDefined();
      expect(await store.get("orders", "o-2")).toBeUndefined();
      expect(await store.outboxSize()).toBe(1);
      await store.write({ mutations: [mutation(3)] });
      expect((await store.pendingMutations()).map((m) => m.device_seq)).toEqual([1, 2]);
    });

    test("a repeated mutation_id is refused, not duplicated", async () => {
      const id = "0193a6f2-0000-7000-8000-0000000000aa";
      await store.write({ mutations: [{ ...mutation(1), mutation_id: id }] });
      await expect(store.write({ mutations: [{ ...mutation(1), mutation_id: id }] })).rejects.toBeDefined();
      expect(await store.outboxSize()).toBe(1);
    });

    test("an unknown table is an error", async () => {
      await expect(store.write({ puts: [{ table: "nope", row: { id: "x" } }] })).rejects.toThrow();
    });

    test("pending is oldest first and respects the limit", async () => {
      await store.write({ mutations: Array.from({ length: 5 }, (_, i) => mutation(i)) });
      expect((await store.pendingMutations(2)).map((m) => m.device_seq)).toEqual([1, 2]);
    });

    test("applied, duplicate and needs_review leave the outbox; retry stays", async () => {
      const q = await store.write({ mutations: [mutation(1), mutation(2), mutation(3), mutation(4)] });
      const [a, b, c, d] = q.map((m) => m.mutation_id);
      await store.applyOutcomes([
        { mutation_id: a ?? "", result: "applied" },
        { mutation_id: b ?? "", result: "duplicate" },
        { mutation_id: c ?? "", result: "needs_review" },
        { mutation_id: d ?? "", result: "retry" },
      ]);
      expect((await store.pendingMutations()).map((m) => m.mutation_id)).toEqual([d ?? ""]);
      expect(await store.rejectedMutations()).toEqual([]);
    });

    test("a rejected mutation moves to the review list and is not thrown away", async () => {
      const q = await store.write({ mutations: [mutation(1)] });
      await store.applyOutcomes([
        {
          mutation_id: q[0]?.mutation_id ?? "",
          result: "rejected",
          code: "invalid_payload",
          message: "total salah",
        },
      ]);
      expect(await store.outboxSize()).toBe(0);
      const rejected = await store.rejectedMutations();
      expect(rejected).toHaveLength(1);
      expect(rejected[0]?.mutation).toEqual(q[0] as never);
      expect(rejected[0]?.code).toBe("invalid_payload");
    });

    test("an answer for an unknown mutation is ignored", async () => {
      await store.applyOutcomes([
        { mutation_id: "0193a6f2-0000-7000-8000-0000000000bb", result: "rejected" },
      ]);
      expect(await store.rejectedMutations()).toEqual([]);
    });

    test("list, count and meta", async () => {
      await store.write({
        puts: [
          { table: "orders", row: { id: "o-1" } },
          { table: "orders", row: { id: "o-2" } },
          { table: "customers", row: { id: "c-1", name: "Budi" } },
        ],
      });
      expect(await store.count("orders")).toBe(2);
      expect(await store.list("orders", { limit: 1 })).toHaveLength(1);
      expect(await store.getMeta("cursor")).toBeUndefined();
      await store.setMeta("cursor", 42);
      expect(await store.getMeta("cursor")).toBe(42);
      await expect(store.setMeta("device_seq", 1)).rejects.toThrow();
    });

    test("writing the same row again updates it (it never creates a second one)", async () => {
      await store.write({ puts: [{ table: "orders", row: { id: "o-1", status: "open" } }] });
      await store.write({ puts: [{ table: "orders", row: { id: "o-1", status: "paid" } }] });
      expect(await store.count("orders")).toBe(1);
      expect(await store.get("orders", "o-1")).toEqual({ id: "o-1", status: "paid" });
    });
  });
}
