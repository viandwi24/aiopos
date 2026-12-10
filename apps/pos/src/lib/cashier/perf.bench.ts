// US-161: cart and checkout cost on the cashier's own CPU, for NFR-01 (add to cart < 100 ms) and the
// compute-and-save part of NFR-02 (cash payment including the local save < 300 ms).
//
//   cd apps/pos && bun src/lib/cashier/perf.bench.ts
//
// It is not a test (the name does not match bun's test patterns), so `bun run check` skips it. It measures
// this machine, not the reference tablet (NFR-09): the numbers are a floor. Divide the budget by the ratio
// of the tablet to this machine (see docs/qa/performance-report.md) before reading a result as a pass.
// The local save uses fake-indexeddb, an in-memory IndexedDB: it shows the cost of our code around the
// store (rows, one outbox mutation, one transaction), not of real flash storage.

import { openIndexedDbStore } from "@pos/sync";
import { IDBFactory } from "fake-indexeddb";
import { activeLines, addItem, type Deps, totals } from "./cart";
import { completeCash } from "./checkout";
import { CASHIER, emptyCart, IDENTITY, NO_TAX, product } from "./fixtures";
import type { Cart, Shift } from "./types";

let n = 0;
const deps: Deps = {
  id: () => `0193a6f2-6000-7000-8000-${String(++n).padStart(12, "0")}`,
  now: () => new Date("2026-12-06T03:10:00.000Z"),
};
const SHIFT: Shift = {
  id: "0193a6f2-0000-7000-8000-0000000000aa",
  business_id: IDENTITY.business_id,
  outlet_id: IDENTITY.outlet_id,
  device_id: IDENTITY.device_id,
  status: "open",
  opened_by: CASHIER.membership_id,
  opened_at: "2026-12-06T02:00:00.000Z",
  opening_cash: 100_000,
};

const ms = (t0: number): number => performance.now() - t0;
const out = (line: string): void => {
  process.stdout.write(`${line}\n`);
};

function report(name: string, samples: number[]): void {
  const s = [...samples].sort((a, b) => a - b);
  const at = (p: number): number => s[Math.min(s.length - 1, Math.floor(s.length * p))] ?? 0;
  const f = (v: number): string => `${v.toFixed(3)} ms`.padStart(10);
  out(
    `${name.padEnd(54)} n=${String(s.length).padEnd(6)} p50=${f(at(0.5))} p95=${f(at(0.95))} p99=${f(at(0.99))} max=${f(at(1))}`,
  );
}

// A cart with tax, service charge and rounding, so totals() does all its work.
const pricing = {
  ...NO_TAX,
  tax_rate_bp: 1100,
  service_charge_bp: 500,
  service_order_types: ["dine_in" as const],
  rounding_mode: "nearest" as const,
  rounding_unit: 100,
};
const base = (): Cart => ({ ...emptyCart(pricing), order_type: "dine_in" });
const catalog = Array.from({ length: 300 }, (_, i) => product(i + 1, `Menu ${i + 1}`, 5000 + (i % 40) * 500));

// 1. NFR-01: one tap = addItem + totals (the cart panel recomputes on every change).
for (const size of [0, 10, 30, 100]) {
  let cart = base();
  for (let i = 0; i < size; i++) {
    const p = catalog[i % catalog.length];
    if (p) cart = addItem(cart, p, p.variants[0] as (typeof p.variants)[number], deps);
  }
  const samples: number[] = [];
  for (let i = 0; i < 20_000; i++) {
    const p = catalog[(size + i) % catalog.length];
    if (!p) continue;
    const t0 = performance.now();
    const next = addItem(cart, p, p.variants[0] as (typeof p.variants)[number], deps);
    totals(next);
    samples.push(ms(t0));
    if (activeLines(next).length < size + 5) cart = next; // keep the cart near the size under test
  }
  report(`add item + totals, cart of ~${size} lines`, samples);
}

// 2. NFR-02: pay in cash = completeCash (validation, money, rows, payload) + one local write.
const store = await openIndexedDbStore({ name: "perf", factory: new IDBFactory() });
for (const size of [3, 10, 30]) {
  const compute: number[] = [];
  const total: number[] = [];
  for (let i = 0; i < 2000; i++) {
    let cart = base();
    for (let j = 0; j < size; j++) {
      const p = catalog[(i + j) % catalog.length];
      if (p) cart = addItem(cart, p, p.variants[0] as (typeof p.variants)[number], deps);
    }
    const t0 = performance.now();
    const done = completeCash(cart, SHIFT, CASHIER, 10_000_000, deps);
    if ("error" in done) throw new Error(done.error);
    compute.push(ms(t0));
    await store.write({
      puts: done.puts,
      mutations: [{ type: "order.complete", actor_id: CASHIER.membership_id, payload: done.payload }],
    });
    total.push(ms(t0));
  }
  report(`pay cash: compute only, cart of ${size} lines`, compute);
  report(`pay cash: compute + local save, cart of ${size} lines`, total);
}
out(`outbox after the run: ${await store.outboxSize()} mutations`);
store.close();
