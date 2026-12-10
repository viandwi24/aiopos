import { describe, expect, test } from "bun:test";
import type { Row } from "@pos/sync";
import { IDBFactory } from "fake-indexeddb";
import type { Deps } from "./cart";
import { completeOrder } from "./checkout";
import { CashierEngine } from "./engine";
import { CASHIER, IDENTITY, product } from "./fixtures";
import { PAYMENT_METHODS_TABLE } from "./methods";
import { CashierRepository, META } from "./repository";
import { openCashierStore } from "./store";

let seq = 0;
const deps: Deps = {
  id: () => `0193a6f2-7000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date("2026-12-06T03:00:00.000Z"),
};
const CASH = { id: "m1", code: "cash", name: "Tunai", kind: "cash" as const, sort: 0 };
const QRIS = { id: "m3", code: "qris", name: "QRIS", kind: "qris" as const, sort: 2 };
const nasi = product(1, "Nasi Goreng", 25_000, {
  variants: [{ id: "v-ng", name: "Standar", sku: "NG-1", barcode: null, price: 25_000, is_default: true }],
});
const kopi = product(2, "Kopi", 22_500, {
  variants: [{ id: "v-k", name: "Standar", sku: "KP", barcode: null, price: 22_500, is_default: true }],
});

async function ready() {
  const store = await openCashierStore(new IDBFactory());
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.session, CASHIER);
  await store.setMeta(META.settings, { tax_rate_bp: 0 });
  await store.write({
    puts: [
      { table: PAYMENT_METHODS_TABLE, row: CASH },
      { table: PAYMENT_METHODS_TABLE, row: QRIS },
      ...[nasi, kopi].flatMap((p) => [
        { table: "products", row: { id: p.id, name: p.name, category_id: null, kind: "item" } },
        ...p.variants.map((v) => ({
          table: "product_variants",
          row: {
            id: v.id,
            product_id: p.id,
            name: v.name,
            sku: v.sku,
            barcode: null,
            price: v.price,
            is_default: true,
          },
        })),
      ]),
    ],
  });
  const engine = new CashierEngine(new CashierRepository(store), deps);
  await engine.init();
  engine.tap(nasi.id);
  engine.tap(kopi.id); // Rp47.500
  await engine.startPay();
  await engine.openShift(100_000);
  return { engine, store };
}

describe("QRIS in the sale", () => {
  test("the target is the order on screen and the signed-in cashier", async () => {
    const { engine } = await ready();
    expect(await engine.qrisTarget()).toEqual({
      order_id: engine.snapshot().cart?.id as string,
      actor_id: CASHIER.membership_id,
    });
  });

  test("the whole order by QRIS: one payment with intent_id and the captured amount, no tendered or change", async () => {
    const { engine, store } = await ready();
    await engine.payQris(QRIS, { intent_id: "intent-1", amount: 47_500 });
    expect(engine.snapshot().pay.step).toBe("done");
    const m = (await store.pendingMutations()).find((x) => x.type === "order.complete");
    const payments = ((m as NonNullable<typeof m>).payload as { payments: Row[] }).payments;
    expect(payments).toHaveLength(1);
    expect(payments[0]).toMatchObject({
      method_code: "qris",
      amount: 47_500,
      intent_id: "intent-1",
      status: "captured",
    });
    expect("tendered" in payments[0]).toBe(false);
    expect("change_due" in payments[0]).toBe(false);
    expect(engine.snapshot().pay.sale?.change).toBe(0);
  });

  test("mixed: cash first, then QRIS for the rest closes the order with both", async () => {
    const { engine, store } = await ready();
    await engine.payWith(CASH, 20_000, { partial: true });
    expect(engine.snapshot().pay.step).toBe("cash");
    await engine.payQris(QRIS, { intent_id: "intent-2", amount: 27_500 });
    expect(engine.snapshot().pay.step).toBe("done");
    const m = (await store.pendingMutations()).find((x) => x.type === "order.complete");
    const payments = ((m as NonNullable<typeof m>).payload as { payments: Row[] }).payments;
    expect(payments.map((p) => [p.method_code, p.amount])).toEqual([
      ["cash", 20_000],
      ["qris", 27_500],
    ]);
  });

  test("QRIS first as a part: it stays on the sale and cannot be removed", async () => {
    const { engine } = await ready();
    await engine.payQris(QRIS, { intent_id: "intent-3", amount: 10_000 });
    const s = engine.snapshot().pay;
    expect(s.step).toBe("cash");
    expect(s.tenders).toHaveLength(1);
    engine.removeTender(s.tenders[0].id);
    expect(engine.snapshot().pay.tenders).toHaveLength(1);
  });

  test("a QRIS payment without a bill is refused", () => {
    const r = completeOrder(
      { id: "o", number: "N", lines: [], identity: IDENTITY } as never,
      null,
      CASHIER,
      [{ method_code: "qris", method_name: "QRIS", kind: "qris", tendered: 1_000 }],
      deps,
    );
    expect("error" in r).toBe(true);
  });
});
