import { describe, expect, test } from "bun:test";
import { isReceiptToken } from "@pos/contracts";
import { IDBFactory } from "fake-indexeddb";
import type { Deps } from "./cart";
import { CashierEngine, type CashierHooks } from "./engine";
import { CASHIER, IDENTITY, product } from "./fixtures";
import { CashierRepository, META } from "./repository";
import { openCashierStore } from "./store";

let seq = 0;
const deps: Deps = {
  id: () => `0193a6f2-5000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date("2026-12-06T03:00:00.000Z"),
};

// 47.500 with no tax: 25.000 + 22.500 (a 4,5 kg weighed item at 5.000 would also do; keep it simple).
const nasi = product(1, "Nasi Goreng", 25_000, {
  variants: [{ id: "v-ng", name: "Standar", sku: "NG-1", barcode: null, price: 25_000, is_default: true }],
});
const kopi = product(2, "Kopi", 22_500, {
  variants: [{ id: "v-k", name: "Standar", sku: "KP", barcode: null, price: 22_500, is_default: true }],
});

async function boot(
  opts: { factory?: IDBFactory; settings?: Record<string, unknown>; hooks?: CashierHooks } = {},
) {
  const factory = opts.factory ?? new IDBFactory();
  const store = await openCashierStore(factory);
  if (opts.factory === undefined) {
    await store.setMeta(META.device, IDENTITY);
    await store.setMeta(META.session, CASHIER);
    await store.setMeta(META.settings, opts.settings ?? { tax_rate_bp: 0 });
    await store.write({
      puts: [nasi, kopi].flatMap((p) => [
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
    });
  }
  const repo = new CashierRepository(store);
  const engine = new CashierEngine(repo, deps, opts.hooks);
  await engine.init();
  return { engine, store, factory, repo };
}

/** A cart of Rp47.500 and the shift open, ready for the amount. */
async function readyToPay() {
  const b = await boot();
  b.engine.tap(nasi.id);
  b.engine.tap(kopi.id);
  await b.engine.startPay();
  await b.engine.openShift(200_000);
  return b;
}

const types = async (store: Awaited<ReturnType<typeof boot>>["store"]) =>
  (await store.pendingMutations()).map((m) => m.type);

test("a second tab editing the same order after it was paid", async () => {
  const a = await readyToPay();
  const b = await boot({ factory: a.factory });
  const orderId = a.engine.snapshot().cart?.id ?? "";
  await a.engine.payCash(50_000);
  b.engine.tap(nasi.id);
  await b.engine.flush();
  await b.engine.startPay();
  if (b.engine.snapshot().pay.step === "shift") await b.engine.openShift(0);
  await b.engine.payCash(100_000);
  const t = (await types(a.store)).filter((x) => x === "order.complete").length;
  expect({
    complete: t,
    payments: await a.store.count("payments"),
    status: (await a.store.get("orders", orderId))?.status,
  }).toEqual({ complete: 1, payments: 1, status: "paid" });
});

describe("opening the shift", () => {
  test("Bayar without an open shift asks for the starting cash first", async () => {
    const { engine, store } = await boot();
    engine.tap(nasi.id);
    await engine.startPay();
    expect(engine.snapshot().pay.step).toBe("shift");
    await engine.openShift(200_000);
    expect(engine.snapshot().pay.step).toBe("cash");
    expect(engine.snapshot().shift).toMatchObject({ status: "open", opening_cash: 200_000 });
    expect(await types(store)).toEqual(["shift.open"]);
  });

  test("with a shift already open the amount screen comes straight up", async () => {
    const first = await readyToPay();
    await first.engine.closePay();
    first.engine.tap(nasi.id);
    await first.engine.startPay();
    expect(first.engine.snapshot().pay.step).toBe("cash");
    expect(await types(first.store)).toEqual(["shift.open"]); // not a second one
  });

  test("two tabs opening the shift at once make one shift", async () => {
    const a = await boot();
    const identity = IDENTITY;
    const [s1, s2] = await Promise.all([
      a.repo.openShift(identity, CASHIER, 1000, deps),
      a.repo.openShift(identity, CASHIER, 2000, deps),
    ]);
    expect(s1.id).toBe(s2.id);
    expect((await a.store.list("shifts")).length).toBe(1);
  });

  test("a business without the shift rule pays at once and the payment has no shift", async () => {
    const { engine, store } = await boot({ settings: { tax_rate_bp: 0, shift_required: false } });
    engine.tap(nasi.id);
    await engine.startPay();
    expect(engine.snapshot().pay.step).toBe("cash");
    await engine.payCash(25_000);
    expect(engine.snapshot().pay.step).toBe("done");
    const [payment] = await store.list("payments");
    expect(payment.shift_id).toBeNull();
    // CORE-22: the digital receipt token follows the mutation that paid the order.
    expect(await types(store)).toEqual(["order.complete", "receipt.link"]);
  });

  test("an empty cart cannot be paid", async () => {
    const { engine } = await boot();
    await engine.startPay();
    expect(engine.snapshot().pay.step).toBe("closed");
  });
});

describe("paying cash", () => {
  test("Rp100.000 for Rp47.500 records Rp52.500 change and one order.complete", async () => {
    const { engine, store } = await readyToPay();
    await engine.payCash(100_000);
    const pay = engine.snapshot().pay;
    expect(pay.step).toBe("done");
    expect(pay.sale).toMatchObject({ total: 47_500, tendered: 100_000, change: 52_500 });

    const [payment] = await store.list("payments");
    expect(payment).toMatchObject({
      method_code: "cash",
      amount: 47_500,
      tendered: 100_000,
      change_due: 52_500,
      status: "captured",
    });
    expect(payment.shift_id).toBe(engine.snapshot().shift?.id);

    const order = await store.get("orders", engine.snapshot().cart?.id ?? "");
    expect(order).toMatchObject({
      status: "paid",
      paid_total: 47_500,
      total: 47_500,
      closed_by: CASHIER.membership_id,
    });

    const pending = await store.pendingMutations();
    expect(pending.map((m) => m.type)).toEqual(["shift.open", "order.complete", "receipt.link"]);
    const link = pending[2].payload as { order_id: string; token: string };
    expect(link.order_id).toBe((pending[1].payload as { order: { id: string } }).order.id);
    expect(isReceiptToken(link.token)).toBe(true);
    expect((await store.get("orders", link.order_id))?.receipt_token).toBe(link.token);
    expect(engine.snapshot().pay.sale?.receipt_token).toBe(link.token);
    const payload = pending[1].payload as {
      order: Record<string, unknown>;
      lines: Array<Record<string, unknown>>;
      payments: Array<Record<string, unknown>>;
    };
    expect(payload.order).toMatchObject({ number: "KMG-K1-261206-0001", total: 47_500, status: "paid" });
    expect(payload.order).not.toHaveProperty("line_ids"); // local-only column
    expect(payload.order.service_order_types).toEqual([]); // the rule the cart was priced with
    expect(payload.lines.map((l) => [l.product_name, l.gross, l.net])).toEqual([
      ["Nasi Goreng", 25_000, 25_000],
      ["Kopi", 22_500, 22_500],
    ]);
    expect(payload.lines[0]).not.toHaveProperty("qty_milli");
    expect(payload.payments).toEqual([payment]);
    expect(pending[1].actor_id).toBe(CASHIER.membership_id);
  });

  test("exact amount: no change", async () => {
    const { engine } = await readyToPay();
    await engine.payCash(47_500);
    expect(engine.snapshot().pay.sale?.change).toBe(0);
  });

  test("less than the total is refused and nothing is written", async () => {
    const { engine, store } = await readyToPay();
    await engine.payCash(47_499);
    expect(engine.snapshot().pay).toMatchObject({ step: "cash", error: "short" });
    expect(await store.count("payments")).toBe(0);
    expect(await types(store)).toEqual(["shift.open"]);
  });

  test("a double tap pays once", async () => {
    const { engine, store } = await readyToPay();
    await Promise.all([engine.payCash(50_000), engine.payCash(50_000)]);
    expect(await store.count("payments")).toBe(1);
    expect((await types(store)).filter((t) => t === "order.complete")).toHaveLength(1);
  });

  test("the same order paid from a second tab is not paid twice", async () => {
    const { engine, store, repo } = await readyToPay();
    const cart = engine.snapshot().cart;
    if (!cart) throw new Error("no cart");
    await engine.payCash(50_000);
    const again = await repo.complete(
      cart,
      CASHIER,
      [{ method_code: "cash", method_name: "Tunai", kind: "cash", tendered: 50_000 }],
      deps,
      { shiftRequired: true },
    );
    expect(again).toEqual({ error: "already_paid" });
    expect(await store.count("payments")).toBe(1);
  });

  test("a failed write records nothing and the same tap works afterwards", async () => {
    const { engine, store } = await readyToPay();
    const real = store.write.bind(store);
    store.write = () => Promise.reject(new Error("disk full"));
    await engine.payCash(50_000);
    expect(engine.snapshot().pay).toMatchObject({ step: "cash", busy: false, error: "failed" });
    store.write = real;
    expect(await store.count("payments")).toBe(0);
    await engine.payCash(50_000);
    expect(engine.snapshot().pay.step).toBe("done");
    expect((await types(store)).filter((t) => t === "order.complete")).toHaveLength(1);
  });

  test("lines the cashier removed are not sent", async () => {
    const b = await boot();
    b.engine.tap(nasi.id);
    b.engine.tap(kopi.id);
    const kopiLine = b.engine.snapshot().cart?.lines.find((l) => l.product_name === "Kopi");
    b.engine.remove(kopiLine?.id ?? "");
    await b.engine.startPay();
    await b.engine.openShift(0);
    await b.engine.payCash(25_000);
    const complete = (await b.store.pendingMutations()).find((m) => m.type === "order.complete");
    expect(complete).toBeDefined();
    const payload = (complete?.payload ?? { lines: [] }) as { lines: Array<{ product_name: string }> };
    expect(payload.lines.map((l) => l.product_name)).toEqual(["Nasi Goreng"]);
  });

  test("a paid sale is handed to printing; a failing hook does not undo the payment", async () => {
    const paid: Array<{ number: string; tendered: number; lines: number; cashier: string }> = [];
    let boom = false;
    const b = await boot({
      hooks: {
        onPaid: (p) => {
          paid.push({
            number: p.sale.number,
            tendered: p.sale.tendered,
            lines: p.cart.lines.length,
            cashier: p.cashierName,
          });
          if (boom) throw new Error("printer exploded");
        },
      },
    });
    b.engine.tap(nasi.id);
    await b.engine.startPay();
    await b.engine.openShift(0);
    await b.engine.payCash(25_000);
    expect(paid).toHaveLength(1);
    expect(paid[0]?.tendered).toBe(25_000);
    expect(paid[0]?.cashier).toBe("Sari");

    boom = true;
    await b.engine.closePay();
    b.engine.tap(kopi.id);
    await b.engine.startPay();
    await b.engine.payCash(22_500);
    expect(b.engine.snapshot().pay?.step).toBe("done");
    expect((await types(b.store)).filter((t) => t === "order.complete")).toHaveLength(2);
  });

  test("the cart cannot change while the amount screen is open", async () => {
    const { engine } = await readyToPay();
    engine.tap(nasi.id);
    expect(engine.snapshot().cart?.lines).toHaveLength(2);
    expect(engine.scan("x")).toBe("unknown");
  });
});

describe("after payment", () => {
  test("closing the paid screen starts the next order", async () => {
    const { engine } = await readyToPay();
    await engine.payCash(50_000);
    await engine.closePay();
    expect(engine.snapshot().pay.step).toBe("closed");
    expect(engine.snapshot().cart?.number).toBe("KMG-K1-261206-0002");
    expect(engine.snapshot().cart?.lines).toHaveLength(0);
  });

  test("after a restart on the paid screen the paid order is not brought back", async () => {
    const first = await readyToPay();
    await first.engine.payCash(50_000);
    first.store.close();
    const second = await boot({ factory: first.factory });
    expect(second.engine.snapshot().cart?.lines).toHaveLength(0);
    expect(second.engine.snapshot().cart?.number).toBe("KMG-K1-261206-0002");
    expect(second.engine.snapshot().shift).not.toBeNull(); // the shift stays open
    second.store.close();
  });

  test("going back from the amount screen keeps the cart", async () => {
    const { engine } = await readyToPay();
    await engine.closePay();
    expect(engine.snapshot().pay.step).toBe("closed");
    expect(engine.snapshot().cart?.lines).toHaveLength(2);
  });
});
