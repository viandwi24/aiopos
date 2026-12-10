import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import type { Deps } from "./cart";
import { totals } from "./cart";
import { CashierEngine } from "./engine";
import { CASHIER, IDENTITY, product } from "./fixtures";
import { CashierRepository, META } from "./repository";
import { openCashierStore } from "./store";

let seq = 0;
const deps: Deps = {
  id: () => `0193a6f2-4000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date("2026-12-06T03:00:00.000Z"),
};

const nasi = product(1, "Nasi Goreng", 25_000, {
  variants: [
    { id: "v-ng", name: "Standar", sku: "NG-1", barcode: "8990001", price: 25_000, is_default: true },
  ],
});
const kopi = product(2, "Kopi", 20_000, {
  variants: [
    { id: "v-k1", name: "Panas", sku: "KP", barcode: null, price: 20_000, is_default: true },
    { id: "v-k2", name: "Dingin", sku: "KD", barcode: null, price: 22_000, is_default: false },
  ],
});

async function boot(
  opts: { paired?: boolean; session?: boolean; settings?: boolean; factory?: IDBFactory } = {},
) {
  const factory = opts.factory ?? new IDBFactory();
  const store = await openCashierStore(factory);
  if (opts.paired !== false) await store.setMeta(META.device, IDENTITY);
  if (opts.session !== false) await store.setMeta(META.session, CASHIER);
  if (opts.settings !== false) await store.setMeta(META.settings, { tax_rate_bp: 0 });
  const rows = [nasi, kopi].flatMap((p) => [
    { table: "products", row: { id: p.id, name: p.name, category_id: null, kind: "item" } },
    ...p.variants.map((v) => ({
      table: "product_variants",
      row: {
        id: v.id,
        product_id: p.id,
        name: v.name,
        sku: v.sku,
        barcode: v.barcode,
        price: v.price,
        is_default: v.is_default,
      },
    })),
  ]);
  if (opts.factory === undefined) await store.write({ puts: rows });
  const engine = new CashierEngine(new CashierRepository(store), deps);
  await engine.init();
  return { engine, store, factory };
}

describe("start", () => {
  test("blocked before pairing and before PIN", async () => {
    expect((await boot({ paired: false })).engine.snapshot()).toMatchObject({
      status: "blocked",
      blocked: "not_paired",
    });
    expect((await boot({ session: false })).engine.snapshot()).toMatchObject({
      status: "blocked",
      blocked: "no_session",
    });
  });

  test("ready with an empty cart that already has a receipt number", async () => {
    const { engine } = await boot();
    const s = engine.snapshot();
    expect(s.status).toBe("ready");
    expect(s.cart?.number).toBe("KMG-K1-261206-0001");
    expect(s.cashierName).toBe("Sari");
    expect(s.catalog.products).toHaveLength(2);
  });
});

describe("settings (#142)", () => {
  test("without pulled settings nothing is sold: the screen says so instead of taxing 0", async () => {
    const { engine } = await boot({ settings: false });
    expect(engine.snapshot()).toMatchObject({ status: "blocked", blocked: "no_settings", cart: null });
    engine.tap(nasi.id); // nothing to tap into
    expect(engine.snapshot().cart).toBeNull();
  });

  test("when sync brings the settings the sale starts with that tax rate", async () => {
    const { engine, store } = await boot({ settings: false });
    await store.setMeta(META.settings, { tax_rate_bp: 1100 });
    await engine.refreshData();
    expect(engine.snapshot().status).toBe("ready");
    engine.tap(nasi.id);
    const cart = engine.snapshot().cart;
    expect(cart?.pricing.tax_rate_bp).toBe(1100);
    expect(cart && totals(cart).total).toBe(27_750); // 25.000 + 11%
  });

  test("a rate changed by pull applies to the next order, not to the open one", async () => {
    const { engine, store } = await boot();
    engine.tap(nasi.id);
    await store.setMeta(META.settings, { tax_rate_bp: 1100 });
    await engine.refreshData();
    expect(engine.snapshot().cart?.pricing.tax_rate_bp).toBe(0);
    await engine.newOrder();
    expect(engine.snapshot().cart?.pricing.tax_rate_bp).toBe(1100);
  });
});

describe("tapping and scanning", () => {
  test("one tap adds the product, a second tap makes it 2", async () => {
    const { engine } = await boot();
    expect(engine.tap(nasi.id)).toBe("added");
    engine.tap(nasi.id);
    expect(engine.snapshot().cart?.lines).toHaveLength(1);
    expect(engine.snapshot().cart?.lines[0].qty_milli).toBe(2000);
  });

  test("a product with variants asks which one", async () => {
    const { engine } = await boot();
    expect(engine.tap(kopi.id)).toBe("choose_variant");
    expect(engine.snapshot().cart?.lines).toHaveLength(0);
    engine.add(kopi.id, "v-k2");
    expect(engine.snapshot().cart?.lines[0]).toMatchObject({ variant_name: "Dingin", unit_price: 22_000 });
  });

  test("a known code adds that variant", async () => {
    const { engine } = await boot();
    expect(engine.scan("8990001")).toBe("added");
    expect(engine.snapshot().cart?.lines[0].product_name).toBe("Nasi Goreng");
    expect(engine.snapshot().notice).toEqual({ kind: "added", name: "Nasi Goreng" });
  });

  test("a SKU works as well, and the variant scanned is the one added", async () => {
    const { engine } = await boot();
    engine.scan("kd");
    expect(engine.snapshot().cart?.lines[0].variant_id).toBe("v-k2");
  });

  test("an unknown code adds nothing and says so", async () => {
    const { engine } = await boot();
    expect(engine.scan("000999")).toBe("unknown");
    expect(engine.snapshot().cart?.lines).toHaveLength(0);
    expect(engine.snapshot().notice).toEqual({ kind: "unknown_code", code: "000999" });
    engine.dismissNotice();
    expect(engine.snapshot().notice).toBeNull();
  });
});

describe("saving", () => {
  test("after a restart the cart is as the cashier left it", async () => {
    const first = await boot();
    first.engine.tap(nasi.id);
    first.engine.tap(nasi.id);
    first.engine.add(kopi.id, "v-k2");
    first.engine.setNote(first.engine.snapshot().cart?.lines[0].id ?? "", "pedas");
    await first.engine.flush();
    first.store.close();

    const second = await boot({ factory: first.factory });
    const cart = second.engine.snapshot().cart;
    expect(cart?.number).toBe("KMG-K1-261206-0001");
    expect(cart?.lines.map((l) => [l.product_name, l.qty_milli, l.note])).toEqual([
      ["Nasi Goreng", 2000, "pedas"],
      ["Kopi", 1000, ""],
    ]);
    second.store.close();
  });

  test("many quick taps end in one consistent saved state", async () => {
    const first = await boot();
    for (let i = 0; i < 20; i++) first.engine.tap(nasi.id);
    expect(first.engine.snapshot().save).toBe("saving");
    await first.engine.flush();
    expect(first.engine.snapshot().save).toBe("saved");
    first.store.close();
    const second = await boot({ factory: first.factory });
    expect(second.engine.snapshot().cart?.lines[0].qty_milli).toBe(20_000);
    second.store.close();
  });

  test("a failed save is reported and can be retried", async () => {
    const { engine, store } = await boot();
    const real = store.write.bind(store);
    store.write = () => Promise.reject(new Error("disk full"));
    engine.tap(nasi.id);
    await engine.flush();
    expect(engine.snapshot().save).toBe("error");
    store.write = real;
    engine.retrySave();
    await engine.flush();
    expect(engine.snapshot().save).toBe("saved");
    store.close();
  });

  test("newOrder gives the next number", async () => {
    const { engine } = await boot();
    engine.tap(nasi.id);
    await engine.newOrder();
    expect(engine.snapshot().cart?.number).toBe("KMG-K1-261206-0002");
    expect(engine.snapshot().cart?.lines).toHaveLength(0);
  });

  test("two newOrder calls at once start one draft and burn one number", async () => {
    const { engine } = await boot();
    engine.tap(nasi.id);
    await Promise.all([engine.newOrder(), engine.newOrder()]);
    expect(engine.snapshot().cart?.number).toBe("KMG-K1-261206-0002");
    await engine.newOrder();
    expect(engine.snapshot().cart?.number).toBe("KMG-K1-261206-0003");
  });
});

describe("filters and subscription", () => {
  test("subscribers hear about changes until they leave", async () => {
    const { engine } = await boot();
    const seen: string[] = [];
    const off = engine.subscribe((s) => seen.push(s.query));
    engine.setQuery("nasi");
    off();
    engine.setQuery("kopi");
    expect(seen).toEqual(["nasi"]);
  });
});
