import { describe, expect, test } from "bun:test";
import type { Row } from "@pos/sync";
import { IDBFactory } from "fake-indexeddb";
import type { Deps } from "./cart";
import { CashierEngine } from "./engine";
import { CASHIER, IDENTITY, product } from "./fixtures";
import { PAYMENT_METHODS_TABLE } from "./methods";
import { prepaidFor, registerPrepaidHook } from "./prepaid-hooks";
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
  return { engine, store };
}

const prepaid = (amount: number) => async () => ({ intent_id: "intent-qr", amount, method_code: "qris" });

describe("a bill paid before it reached the till (prepaid hook, PAR-11)", () => {
  test("without a module answering, paying is the same as always", async () => {
    const { engine } = await ready();
    expect(await prepaidFor("any")).toBeNull();
    await engine.startPay();
    await engine.openShift(100_000);
    expect(engine.snapshot().pay.step).toBe("cash");
    expect(engine.snapshot().pay.tenders).toHaveLength(0);
  });

  test("the paid QRIS is taken when Bayar opens and the sale completes with that intent", async () => {
    const { engine, store } = await ready();
    const off = registerPrepaidHook(prepaid(47_500));
    try {
      await engine.startPay();
      await engine.openShift(100_000);
    } finally {
      off();
    }
    expect(engine.snapshot().pay.step).toBe("done");
    const m = (await store.pendingMutations()).find((x) => x.type === "order.complete");
    const payments = ((m as NonNullable<typeof m>).payload as { payments: Row[] }).payments;
    expect(payments).toHaveLength(1);
    expect(payments[0]).toMatchObject({
      method_code: "qris",
      amount: 47_500,
      intent_id: "intent-qr",
      status: "captured",
    });
  });

  test("less than the total is kept as a part for the cashier to finish; more than the total is refused", async () => {
    const part = await ready();
    const off = registerPrepaidHook(prepaid(10_000));
    try {
      await part.engine.startPay();
      await part.engine.openShift(100_000);
    } finally {
      off();
    }
    expect(part.engine.snapshot().pay.step).toBe("cash");
    expect(part.engine.snapshot().pay.tenders.map((t) => t.tendered)).toEqual([10_000]);

    const over = await ready();
    const off2 = registerPrepaidHook(prepaid(90_000));
    try {
      await over.engine.startPay();
      await over.engine.openShift(100_000);
    } finally {
      off2();
    }
    expect(over.engine.snapshot().pay.step).toBe("cash");
    expect(over.engine.snapshot().pay.error).toBe("over");
    expect(over.engine.snapshot().pay.tenders).toHaveLength(0);
  });

  test("a hook that throws never stops a sale", async () => {
    const { engine } = await ready();
    const off = registerPrepaidHook(async () => {
      throw new Error("boom");
    });
    try {
      await engine.startPay();
      await engine.openShift(100_000);
    } finally {
      off();
    }
    expect(engine.snapshot().pay.step).toBe("cash");
  });

  test("a method that is not an enabled QRIS method is not used", async () => {
    const { engine } = await ready();
    const off = registerPrepaidHook(async () => ({ intent_id: "i", amount: 47_500, method_code: "cash" }));
    try {
      await engine.startPay();
      await engine.openShift(100_000);
    } finally {
      off();
    }
    expect(engine.snapshot().pay.tenders).toHaveLength(0);
  });
});
