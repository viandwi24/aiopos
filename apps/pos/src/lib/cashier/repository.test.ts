import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import { addItem, type Deps, removeLine, setQty } from "./cart";
import { CASHIER, IDENTITY, product, SETTINGS } from "./fixtures";
import { CashierRepository, DEFAULT_SETTINGS, META } from "./repository";
import { openCashierStore } from "./store";

let seq = 0;
function makeDeps(iso = "2026-12-06T03:00:00.000Z"): Deps {
  return {
    id: () => `0193a6f2-3000-7000-8000-${String(++seq).padStart(12, "0")}`,
    now: () => new Date(iso),
  };
}

const nasi = product(1, "Nasi Goreng", 25_000);
const teh = product(2, "Es Teh", 5_000);

async function open(factory: IDBFactory) {
  const store = await openCashierStore(factory);
  return { store, repo: new CashierRepository(store) };
}

describe("cart survives closing the app", () => {
  test("lines, quantity and number come back after the store is reopened", async () => {
    const factory = new IDBFactory();
    const deps = makeDeps();
    let { store, repo } = await open(factory);
    let cart = await repo.startOrder(IDENTITY, CASHIER, SETTINGS, deps);
    cart = addItem(cart, nasi, nasi.variants[0], deps);
    cart = addItem(cart, teh, teh.variants[0], deps);
    cart = setQty(cart, cart.lines[0].id, 3000);
    await repo.save(cart);
    store.close(); // the app is force-closed

    ({ store, repo } = await open(factory));
    const back = await repo.loadActive(IDENTITY);
    expect(back).toEqual(cart);
    expect(back?.lines.map((l) => l.qty_milli)).toEqual([3000, 1000]);
    store.close();
  });

  test("a removed line stays removed", async () => {
    const factory = new IDBFactory();
    const deps = makeDeps();
    let { store, repo } = await open(factory);
    let cart = await repo.startOrder(IDENTITY, CASHIER, SETTINGS, deps);
    cart = addItem(cart, nasi, nasi.variants[0], deps);
    cart = removeLine(cart, cart.lines[0].id);
    await repo.save(cart);
    store.close();
    ({ store, repo } = await open(factory));
    expect((await repo.loadActive(IDENTITY))?.lines[0].status).toBe("removed");
    store.close();
  });

  test("a cart is never queued for sync", async () => {
    const { store, repo } = await open(new IDBFactory());
    const deps = makeDeps();
    let cart = await repo.startOrder(IDENTITY, CASHIER, SETTINGS, deps);
    cart = addItem(cart, nasi, nasi.variants[0], deps);
    await repo.save(cart);
    expect(await store.outboxSize()).toBe(0);
    store.close();
  });

  test("the draft is found even when the pointer is lost", async () => {
    const factory = new IDBFactory();
    const deps = makeDeps();
    const { store, repo } = await open(factory);
    const cart = await repo.startOrder(IDENTITY, CASHIER, SETTINGS, deps);
    await store.setMeta(META.active, "gone");
    expect((await repo.loadActive(IDENTITY))?.id).toBe(cart.id);
    store.close();
  });

  test("nothing to restore on a fresh device", async () => {
    const { store, repo } = await open(new IDBFactory());
    expect(await repo.loadActive(IDENTITY)).toBeNull();
    store.close();
  });

  test("a draft of another device is not restored", async () => {
    const { store, repo } = await open(new IDBFactory());
    await repo.startOrder(IDENTITY, CASHIER, SETTINGS, makeDeps());
    expect(await repo.loadActive({ ...IDENTITY, device_id: "other" })).toBeNull();
    store.close();
  });
});

describe("receipt numbers", () => {
  test("count up on one device and keep counting after a restart", async () => {
    const factory = new IDBFactory();
    let { store, repo } = await open(factory);
    const a = await repo.startOrder(IDENTITY, CASHIER, SETTINGS, makeDeps());
    const b = await repo.startOrder(IDENTITY, CASHIER, SETTINGS, makeDeps());
    store.close();
    ({ store, repo } = await open(factory));
    const c = await repo.startOrder(IDENTITY, CASHIER, SETTINGS, makeDeps());
    expect([a.number, b.number, c.number]).toEqual([
      "KMG-K1-261206-0001",
      "KMG-K1-261206-0002",
      "KMG-K1-261206-0003",
    ]);
    store.close();
  });

  test("two devices that never met do not produce the same number", async () => {
    const one = await open(new IDBFactory());
    const two = await open(new IDBFactory());
    const k2 = { ...IDENTITY, device_id: "d2", device_code: "K2" };
    const a = await one.repo.startOrder(IDENTITY, CASHIER, SETTINGS, makeDeps());
    const b = await two.repo.startOrder(k2, CASHIER, SETTINGS, makeDeps());
    expect(a.number).not.toBe(b.number);
    one.store.close();
    two.store.close();
  });

  test("started at the same moment, they still differ", async () => {
    const { store, repo } = await open(new IDBFactory());
    const carts = await Promise.all(
      [1, 2, 3, 4, 5].map(() => repo.startOrder(IDENTITY, CASHIER, SETTINGS, makeDeps())),
    );
    expect(new Set(carts.map((c) => c.number)).size).toBe(5);
    store.close();
  });

  test("a new day starts again at 0001", async () => {
    const { store, repo } = await open(new IDBFactory());
    await repo.startOrder(IDENTITY, CASHIER, SETTINGS, makeDeps("2026-12-06T03:00:00.000Z"));
    const next = await repo.startOrder(IDENTITY, CASHIER, SETTINGS, makeDeps("2026-12-07T03:00:00.000Z"));
    expect(next.number).toBe("KMG-K1-261207-0001");
    store.close();
  });
});

describe("what the screen reads", () => {
  test("without pulled settings there are none (no silent tax 0), and a pulled one merges over the defaults", async () => {
    const { store, repo } = await open(new IDBFactory());
    expect(await repo.settings()).toBeNull();
    await store.setMeta(META.settings, { timezone: "Asia/Makassar" }); // no tax rate: not settings
    expect(await repo.settings()).toBeNull();
    await store.setMeta(META.settings, { tax_rate_bp: 0 });
    expect(await repo.settings()).toEqual(DEFAULT_SETTINGS);
    await store.setMeta(META.settings, { tax_rate_bp: 1100, timezone: "Asia/Makassar" });
    expect(await repo.settings()).toMatchObject({
      tax_rate_bp: 1100,
      timezone: "Asia/Makassar",
      rounding_mode: "none",
    });
    store.close();
  });

  test("identity and session are undefined until pairing and PIN", async () => {
    const { store, repo } = await open(new IDBFactory());
    expect(await repo.identity()).toBeUndefined();
    expect(await repo.session()).toBeUndefined();
    await store.setMeta(META.device, IDENTITY);
    await store.setMeta(META.session, CASHIER);
    expect(await repo.identity()).toEqual(IDENTITY);
    expect(await repo.session()).toEqual(CASHIER);
    store.close();
  });

  test("catalog comes from the pulled rows", async () => {
    const { store, repo } = await open(new IDBFactory());
    await store.write({
      puts: [
        { table: "categories", row: { id: "c1", name: "Makanan", sort: 1 } },
        { table: "products", row: { id: "p1", name: "Nasi Goreng", category_id: "c1" } },
        {
          table: "product_variants",
          row: { id: "v1", product_id: "p1", sku: "NG", price: 25000, is_default: true },
        },
      ],
    });
    const c = await repo.catalog();
    expect(c.categories).toHaveLength(1);
    expect(c.products[0].variants[0].price).toBe(25_000);
    store.close();
  });
});
