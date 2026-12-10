import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import type { Deps } from "./cart";
import { CashierEngine } from "./engine";
import { CASHIER, IDENTITY, product } from "./fixtures";
import { CashierRepository, META } from "./repository";
import { STAFF_TABLE } from "./staff";
import { openCashierStore } from "./store";
import {
  canTrain,
  NoPrintService,
  startTraining,
  TRAINING_DB_NAME,
  TRAINING_OUTLET,
  TRAINING_PERMISSION,
} from "./training";

let seq = 0;
const deps: Deps = {
  id: () => `0193a6f2-6000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date("2026-12-06T03:00:00.000Z"),
};

const nasi = product(1, "Nasi Goreng", 25_000, {
  variants: [{ id: "v-ng", name: "Standar", sku: "NG-1", barcode: null, price: 25_000, is_default: true }],
});

/** A paired device with a catalog, a staff row, a signed-in cashier, and a real cart that has one line. */
async function realDevice() {
  const factory = new IDBFactory();
  const store = await openCashierStore(factory);
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.session, CASHIER);
  await store.setMeta(META.settings, {
    tax_rate_bp: 0,
    receipt: { business_name: "Warung Sari", show_qr: true },
  });
  await store.setMeta(META.token, "real-device-token");
  await store.setMeta(META.lock, null);
  await store.write({
    puts: [
      { table: "products", row: { id: nasi.id, name: nasi.name, category_id: null, kind: "item" } },
      {
        table: "product_variants",
        row: {
          id: "v-ng",
          product_id: nasi.id,
          name: "Standar",
          sku: "NG-1",
          barcode: null,
          price: 25_000,
          is_default: true,
        },
      },
      {
        table: STAFF_TABLE,
        row: {
          id: CASHIER.membership_id,
          display_name: "Sari",
          role: "cashier",
          pin_hash: "x",
          pin_length: 4,
          permissions: [TRAINING_PERMISSION],
          discount_limit_bp: 0,
        },
      },
      { table: "customers", row: { id: "c1", name: "Budi Asli" } },
    ],
  });
  const repo = new CashierRepository(store);
  const engine = new CashierEngine(repo, deps);
  await engine.init();
  engine.tap(nasi.id);
  await engine.flush();
  return { factory, store, repo, engine };
}

async function sellInTraining(t: Awaited<ReturnType<typeof startTraining>>) {
  t.engine.tap(nasi.id);
  await t.engine.startPay();
  if (t.engine.snapshot().pay.step === "shift") await t.engine.openShift(100_000);
  await t.engine.payCash(30_000);
}

describe("training mode", () => {
  test("starts from the real catalog and settings, with practice receipt numbers and no server link", async () => {
    const real = await realDevice();
    const t = await startTraining(real.store, { factory: real.factory, deps });
    const s = t.engine.snapshot();
    expect(s.status).toBe("ready");
    expect(s.catalog.products.map((p) => p.name)).toEqual(["Nasi Goreng"]);
    expect(s.cart?.number.startsWith(`${TRAINING_OUTLET}-K1-`)).toBe(true);
    expect(s.settings?.receipt?.business_name).toBe("LATIHAN - Warung Sari");
    expect(s.settings?.receipt?.show_qr).toBe(false);
    expect(canTrain(s.permissions)).toBe(true);
    // Nothing that would let the practice talk to the server or show real people.
    expect(await t.store.getMeta(META.token)).toBeUndefined();
    expect(await t.store.count("customers")).toBe(0);
    expect(await t.store.getMeta("sync.cursor")).toBeUndefined();
    await t.end();
  });

  test("a practice sale queues nothing in the real outbox and writes no real orders, payments, shifts or cash", async () => {
    const real = await realDevice();
    const outboxBefore = await real.store.outboxSize();
    const tables = ["orders", "order_lines", "payments", "shifts", "cash_movements"];
    const before = await Promise.all(tables.map((table) => real.store.count(table))); // the real draft cart is in there
    const t = await startTraining(real.store, { factory: real.factory, deps });
    await sellInTraining(t);

    expect(t.engine.snapshot().pay.step).toBe("done");
    expect(await t.store.outboxSize()).toBeGreaterThan(0); // the practice has its own outbox, never pushed
    expect(await t.store.count("orders")).toBe(1);

    expect(await real.store.outboxSize()).toBe(outboxBefore);
    expect(await Promise.all(tables.map((table) => real.store.count(table)))).toEqual(before);
    expect(await real.store.count("payments")).toBe(0);
    expect(await real.store.pendingMutations()).toEqual([]);
    await t.end();
  });

  test("the real cart, session and receipt numbering are untouched after exiting", async () => {
    const real = await realDevice();
    const cartBefore = await real.repo.loadActive(IDENTITY);
    expect(cartBefore?.lines).toHaveLength(1);
    const numberBefore = real.engine.snapshot().cart?.number;
    expect(numberBefore).toBe("KMG-K1-261206-0001");

    const t = await startTraining(real.store, { factory: real.factory, deps });
    await sellInTraining(t);
    await sellInTraining(t); // a second practice sale takes practice number 0002, nobody else's
    await t.end();

    expect(await real.repo.loadActive(IDENTITY)).toEqual(cartBefore);
    expect(await real.repo.session()).toEqual(CASHIER);
    expect(real.engine.snapshot().cart?.number).toBe(numberBefore);
    // A fresh real engine on the same store still starts at 0001: practice used none of the real numbers.
    const again = new CashierEngine(new CashierRepository(real.store), deps);
    await again.init();
    expect(again.snapshot().cart?.number).toBe("KMG-K1-261206-0001");
    expect(again.snapshot().cart?.lines).toHaveLength(1);
  });

  test("exiting deletes the practice data; the next practice starts clean", async () => {
    const real = await realDevice();
    const first = await startTraining(real.store, { factory: real.factory, deps });
    await sellInTraining(first);
    await first.end();
    const second = await startTraining(real.store, { factory: real.factory, deps });
    expect(await second.store.count("orders")).toBeLessThanOrEqual(1); // only the new empty cart, no old sale
    expect(await second.store.count("payments")).toBe(0);
    await second.end();
    const names = (await real.factory.databases()).map((d) => d.name);
    expect(names).not.toContain(TRAINING_DB_NAME);
    expect(names).toContain("pos-local");
  });

  test("a leftover practice database from a killed app is replaced, not resumed", async () => {
    const real = await realDevice();
    const old = await startTraining(real.store, { factory: real.factory, deps });
    await sellInTraining(old);
    old.store.close(); // the page was reloaded: no end()
    const fresh = await startTraining(real.store, { factory: real.factory, deps });
    expect(await fresh.store.count("payments")).toBe(0);
    await fresh.end();
  });

  test("the permission is read from the person's permissions", () => {
    expect(canTrain([TRAINING_PERMISSION])).toBe(true);
    expect(canTrain(["order.create"])).toBe(false);
  });

  test("the practice print service prints and queues nothing", async () => {
    const print = new NoPrintService();
    await print.start();
    await print.printSale({} as never);
    await print.printSlip("k", "o", {} as never, 58);
    expect(await print.reprint("o", {} as never, 58)).toBe(true);
    expect(print.snapshot().unprinted).toBe(0);
    expect(print.snapshot().orders).toEqual({});
  });
});
