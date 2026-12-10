// Runs inside headless Chromium. Exposes a few functions on window for the Playwright specs.
import {
  checkLocalData,
  type LocalStore,
  markInstalled,
  openIndexedDbStore,
  requestPersistentStorage,
  uuidv7,
} from "../../src";

const ACTOR = "0193a6f2-0000-7000-8000-00000000a001";
const LINES_PER_ORDER = 5;

let store: LocalStore | undefined;
let writing = false;

async function open(name: string, durability?: IDBTransactionDurability): Promise<LocalStore> {
  store?.close();
  store = await openIndexedDbStore({ name, durability });
  return store;
}

/** One cashier sale as it is saved on the device: order, lines, payment and its mutation in one transaction. */
function sale(n: number) {
  const orderId = uuidv7();
  const lines = Array.from({ length: LINES_PER_ORDER }, (_, i) => ({
    id: uuidv7(),
    order_id: orderId,
    product_id: `p-${i}`,
    qty_milli: 1000,
    unit_price: 12_500 + i * 500,
  }));
  const total = lines.reduce((s, l) => s + l.unit_price, 0);
  return {
    orderId,
    batch: {
      puts: [
        { table: "orders", row: { id: orderId, n, status: "paid", total, line_count: lines.length } },
        ...lines.map((row) => ({ table: "order_lines", row })),
        { table: "payments", row: { id: uuidv7(), order_id: orderId, method: "cash", amount: total } },
      ],
      mutations: [
        { type: "order.complete" as const, actor_id: ACTOR, payload: { order_id: orderId, total } },
      ],
    },
  };
}

(window as unknown as { harness: unknown }).harness = {
  open,

  /** Install the device (marker in localStorage + record in the database), then have the browser delete the database. */
  async installThenLoseDatabase(name: string) {
    const s = await open(name);
    const installed = await markInstalled(s, { device_id: uuidv7() });
    const before = await checkLocalData(s);
    s.close();
    store = undefined;
    await new Promise<void>((resolve, reject) => {
      const req = indexedDB.deleteDatabase(name);
      req.onsuccess = () => resolve();
      req.onerror = () => reject(req.error);
    });
    const reopened = await open(name);
    const after = await checkLocalData(reopened);
    const persist = await requestPersistentStorage();
    return { installed, before: before.state, after: after.state, persist };
  },

  /** Write `count` orders one after another and time each (ms, from write start to committed). */
  async benchmark(name: string, count: number, durability?: IDBTransactionDurability): Promise<number[]> {
    const s = await open(name, durability);
    const timings: number[] = [];
    for (let i = 0; i < count; i++) {
      const { batch } = sale(i);
      const t0 = performance.now();
      await s.write(batch);
      timings.push(performance.now() - t0);
    }
    return timings;
  },

  /** Keep writing orders until the page dies. `acked` counts writes the store reported as committed. */
  async startWriting(
    name: string,
    from: number,
    durability?: IDBTransactionDurability,
    paceMs = 0,
  ): Promise<void> {
    const s = await open(name, durability);
    writing = true;
    (window as unknown as { acked: number }).acked = 0;
    void (async () => {
      for (let i = from; writing; i++) {
        await s.write(sale(i).batch);
        if (paceMs > 0) await new Promise((r) => setTimeout(r, paceMs));
        (window as unknown as { acked: number }).acked += 1;
      }
    })();
  },

  stopWriting(): void {
    writing = false;
  },

  /** Check the data left on the device. Every finding is a half-written or lost record. */
  async verify(name: string) {
    const s = await open(name);
    const [orders, lines, payments, pending] = await Promise.all([
      s.list<{ id: string; line_count: number }>("orders"),
      s.list<{ id: string; order_id: string }>("order_lines"),
      s.list<{ id: string; order_id: string }>("payments"),
      s.pendingMutations(1_000_000),
    ]);
    const problems: string[] = [];
    const linesBy = new Map<string, number>();
    for (const l of lines) linesBy.set(l.order_id, (linesBy.get(l.order_id) ?? 0) + 1);
    const paymentsBy = new Map<string, number>();
    for (const p of payments) paymentsBy.set(p.order_id, (paymentsBy.get(p.order_id) ?? 0) + 1);
    const mutationBy = new Map<string, number>();
    for (const m of pending) {
      if (m.type !== "order.complete") continue;
      const id = (m.payload as { order_id: string }).order_id;
      mutationBy.set(id, (mutationBy.get(id) ?? 0) + 1);
    }
    const orderIds = new Set(orders.map((o) => o.id));
    for (const o of orders) {
      if (linesBy.get(o.id) !== o.line_count) problems.push(`order ${o.id}: ${linesBy.get(o.id) ?? 0} lines`);
      if (paymentsBy.get(o.id) !== 1) problems.push(`order ${o.id}: ${paymentsBy.get(o.id) ?? 0} payments`);
      if (mutationBy.get(o.id) !== 1) problems.push(`order ${o.id}: ${mutationBy.get(o.id) ?? 0} mutations`);
    }
    for (const l of lines) if (!orderIds.has(l.order_id)) problems.push(`line ${l.id} has no order`);
    for (const p of payments) if (!orderIds.has(p.order_id)) problems.push(`payment ${p.id} has no order`);
    for (const id of mutationBy.keys())
      if (!orderIds.has(id)) problems.push(`mutation for missing order ${id}`);
    pending.forEach((m, i) => {
      if (m.device_seq !== i + 1) problems.push(`device_seq ${m.device_seq} at position ${i + 1}`);
    });
    // the counter must continue from the last mutation, never reuse a number
    const [next] = await s.write({ mutations: [{ type: "device.heartbeat", actor_id: ACTOR, payload: {} }] });
    if (next?.device_seq !== pending.length + 1) {
      problems.push(`counter gave ${next?.device_seq}, expected ${pending.length + 1}`);
    }
    return {
      orders: orders.length,
      lines: lines.length,
      payments: payments.length,
      mutations: pending.length,
      problems,
    };
  },
};
