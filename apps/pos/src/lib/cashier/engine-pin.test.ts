import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import type { Deps } from "./cart";
import { CashierEngine } from "./engine";
import { CASHIER, IDENTITY } from "./fixtures";
import { inlineVerifier } from "./pin/inline";
import { PinLogin } from "./pin/login";
import { makePhc } from "./pin/make";
import { CashierRepository, inPageLocks, META } from "./repository";
import { STAFF_TABLE, type StaffRow } from "./staff";
import { openCashierStore } from "./store";

let seq = 0;
const deps: Deps = {
  id: () => `0193a6f2-5000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date("2026-12-09T03:00:00.000Z"),
};
const LIGHT = { m: 64, t: 1, p: 1 };
const BUDI = "0193a6f2-0000-7000-8000-000000000011";

function staff(id: string, name: string, pin: string, over: Partial<StaffRow> = {}): StaffRow {
  return {
    id,
    display_name: name,
    role: "cashier",
    pin_hash: makePhc(pin, LIGHT),
    pin_length: pin.length,
    permissions: [],
    discount_limit_bp: 0,
    archived_at: null,
    ...over,
  };
}

async function boot(opts: { session?: boolean; revoked?: boolean; lock?: string } = {}) {
  const store = await openCashierStore(new IDBFactory());
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.settings, { tax_rate_bp: 0 });
  if (opts.session !== false) await store.setMeta(META.session, CASHIER);
  if (opts.revoked) await store.setMeta(META.revoked, "2026-12-09T00:00:00Z");
  if (opts.lock) await store.setMeta(META.lock, opts.lock);
  await store.write({
    puts: [
      { table: STAFF_TABLE, row: staff(CASHIER.membership_id, "Sari", "4821") },
      { table: STAFF_TABLE, row: staff(BUDI, "Budi", "1357") },
      {
        table: "products",
        row: { id: "p1", name: "Nasi", category_id: null, kind: "item" },
      },
      {
        table: "product_variants",
        row: {
          id: "v1",
          product_id: "p1",
          name: "Std",
          sku: "N",
          barcode: null,
          price: 25_000,
          is_default: true,
        },
      },
    ],
  });
  const locks = inPageLocks();
  const login = new PinLogin(store, inlineVerifier, { locks, now: () => Date.parse("2026-12-09T03:00:00Z") });
  const engine = new CashierEngine(new CashierRepository(store, locks), deps, {}, login);
  await engine.init();
  return { engine, store };
}

describe("PIN gate", () => {
  test("no session: blocked with the list of staff, sorted by name", async () => {
    const { engine } = await boot({ session: false });
    const s = engine.snapshot();
    expect(s).toMatchObject({ status: "blocked", blocked: "no_session" });
    expect(s.staff.map((x) => x.display_name)).toEqual(["Budi", "Sari"]);
    expect(JSON.stringify(s)).not.toContain("argon2id");
  });

  test("signing in with the right PIN opens the sale as that person", async () => {
    const { engine, store } = await boot({ session: false });
    expect(await engine.signIn(BUDI, "9999")).toMatchObject({ ok: false, reason: "wrong", remaining: 4 });
    expect(engine.snapshot().status).toBe("blocked");
    expect(await engine.signIn(BUDI, "1357")).toMatchObject({ ok: true });
    expect(engine.snapshot()).toMatchObject({ status: "ready", blocked: null, cashierName: "Budi" });
    expect((await store.getMeta<{ membership_id: string }>(META.session))?.membership_id).toBe(BUDI);
  });

  test("a revoked device is blocked even with a session, and stays blocked after a reload", async () => {
    const { engine } = await boot({ revoked: true });
    expect(engine.snapshot()).toMatchObject({ status: "blocked", blocked: "revoked" });
    expect(engine.snapshot().cart).toBeNull();
  });

  test("a lock mark survives a reload: the PIN is asked again, with the reason", async () => {
    const { engine } = await boot({ lock: "idle" });
    expect(engine.snapshot()).toMatchObject({ status: "blocked", blocked: "locked", lockReason: "idle" });
    expect(await engine.signIn(CASHIER.membership_id, "4821")).toMatchObject({ ok: true });
    expect(engine.snapshot()).toMatchObject({ status: "ready", lockReason: null });
  });
});

describe("switching cashier keeps the cart", () => {
  test("the order and its lines stay, the new name shows, the creator is unchanged", async () => {
    const { engine, store } = await boot();
    engine.add("p1", "v1");
    await engine.flush();
    const cartId = engine.snapshot().cart?.id;
    await engine.openSwitch();
    expect(engine.snapshot().switching).toBe(true);
    expect(engine.snapshot().staff.length).toBe(2);
    expect(await engine.signIn(BUDI, "1357")).toMatchObject({ ok: true });
    const s = engine.snapshot();
    expect(s).toMatchObject({ status: "ready", cashierName: "Budi", switching: false });
    expect(s.cart?.id).toBe(cartId);
    expect(s.cart?.lines.length).toBe(1);
    expect(s.cart?.created_by).toBe(CASHIER.membership_id);

    // The payment records who took it.
    await engine.startPay();
    await engine.openShift(100_000);
    await engine.payCash(25_000);
    const payments = await store.list("payments");
    expect(payments[0]?.created_by).toBe(BUDI);
  });

  test("a wrong PIN leaves the old cashier and the switch screen open", async () => {
    const { engine } = await boot();
    await engine.openSwitch();
    expect(await engine.signIn(BUDI, "0000")).toMatchObject({ ok: false });
    expect(engine.snapshot()).toMatchObject({ cashierName: "Sari", switching: true });
  });

  test("the switch screen can be closed; it does not open while paying", async () => {
    const { engine } = await boot();
    engine.add("p1", "v1");
    await engine.openSwitch();
    engine.closeSwitch();
    expect(engine.snapshot().switching).toBe(false);
    await engine.startPay();
    await engine.openSwitch();
    expect(engine.snapshot().switching).toBe(false);
  });

  test("five wrong PINs mark that person as locked in the list", async () => {
    const { engine } = await boot();
    await engine.openSwitch();
    for (let i = 0; i < 5; i++) await engine.signIn(BUDI, "0000");
    const budi = engine.snapshot().staff.find((x) => x.id === BUDI);
    expect(budi?.locked_until).toBe(Date.parse("2026-12-09T03:05:00Z"));
    expect(engine.snapshot().cashierName).toBe("Sari");
  });
});

describe("lock", () => {
  test("idle lock: the cart is saved, hidden, and back after the PIN", async () => {
    const { engine } = await boot();
    engine.add("p1", "v1");
    expect(await engine.lock("idle")).toBe(true);
    const s = engine.snapshot();
    expect(s).toMatchObject({ status: "blocked", blocked: "locked", lockReason: "idle", cart: null });
    await engine.signIn(CASHIER.membership_id, "4821");
    expect(engine.snapshot().cart?.lines.length).toBe(1);
  });

  test("no lock while a payment is open", async () => {
    const { engine } = await boot();
    engine.add("p1", "v1");
    await engine.startPay();
    expect(await engine.lock("idle")).toBe(false);
    expect(engine.snapshot().status).toBe("ready");
  });

  test("refreshData locks with 'removed' when the signed-in person was archived by sync", async () => {
    const { engine, store } = await boot();
    await store.write({
      puts: [
        {
          table: STAFF_TABLE,
          row: staff(CASHIER.membership_id, "Sari", "4821", {
            archived_at: "2026-12-09T02:00:00Z",
            pin_hash: "",
          }),
        },
      ],
    });
    await engine.refreshData();
    expect(engine.snapshot()).toMatchObject({ status: "blocked", blocked: "locked", lockReason: "removed" });
    expect(engine.snapshot().staff.map((x) => x.display_name)).toEqual(["Budi"]);
    expect(await engine.signIn(CASHIER.membership_id, "4821")).toMatchObject({
      ok: false,
      reason: "unknown",
    });
    expect(await engine.signIn(BUDI, "1357")).toMatchObject({ ok: true });
  });

  describe("a person removed while a payment is open", () => {
    const archive = (store: Awaited<ReturnType<typeof boot>>["store"]) =>
      store.write({
        puts: [
          {
            table: STAFF_TABLE,
            row: staff(CASHIER.membership_id, "Sari", "4821", {
              archived_at: "2026-12-09T02:00:00Z",
              pin_hash: "",
            }),
          },
        ],
      });

    test("the lock waits for the payment screen to close, then it comes (back to the cart)", async () => {
      const { engine, store } = await boot();
      engine.add("p1", "v1");
      await engine.startPay();
      await archive(store);
      await engine.refreshData();
      expect(engine.snapshot().status).toBe("ready"); // the payment keeps running
      await engine.closePay();
      expect(engine.snapshot()).toMatchObject({
        status: "blocked",
        blocked: "locked",
        lockReason: "removed",
      });
    });

    test("after the sale is paid, the next order is not sold by the removed person", async () => {
      const { engine, store } = await boot();
      engine.add("p1", "v1");
      await engine.startPay();
      await engine.openShift(0);
      await archive(store);
      await engine.refreshData();
      await engine.payCash(25_000);
      expect(engine.snapshot().pay.step).toBe("done"); // the sale in progress is finished and saved
      await engine.closePay();
      expect(engine.snapshot()).toMatchObject({
        status: "blocked",
        blocked: "locked",
        lockReason: "removed",
      });
    });

    test("a reload does not let the person back in either", async () => {
      const { engine, store } = await boot();
      engine.add("p1", "v1");
      await engine.startPay();
      await archive(store);
      await engine.refreshData(); // lock() said no; nothing was written
      const again = new CashierEngine(
        new CashierRepository(store, inPageLocks()),
        deps,
        {},
        new PinLogin(store, inlineVerifier, { locks: inPageLocks() }),
      );
      await again.init();
      expect(again.snapshot()).toMatchObject({ status: "blocked", blocked: "locked", lockReason: "removed" });
      expect(again.snapshot().staff.map((x) => x.display_name)).toEqual(["Budi"]);
    });
  });

  test("refreshData picks up new products", async () => {
    const { engine, store } = await boot();
    await store.write({
      puts: [
        { table: "products", row: { id: "p2", name: "Teh", category_id: null, kind: "item" } },
        {
          table: "product_variants",
          row: {
            id: "v2",
            product_id: "p2",
            name: "Std",
            sku: "T",
            barcode: null,
            price: 5_000,
            is_default: true,
          },
        },
      ],
    });
    await engine.refreshData();
    expect(engine.snapshot().catalog.products.map((p) => p.name)).toContain("Teh");
  });

  test("deviceRevoked blocks selling", async () => {
    const { engine, store } = await boot();
    await store.setMeta(META.revoked, "2026-12-09T03:00:00Z");
    await engine.deviceRevoked();
    expect(engine.snapshot()).toMatchObject({ status: "blocked", blocked: "revoked" });
  });

  test("a tablet waiting at the PIN screen gets staff that sync brings in later", async () => {
    const { engine, store } = await boot({ session: false });
    expect(engine.snapshot().staff.length).toBe(2);
    await store.write({
      puts: [{ table: STAFF_TABLE, row: staff("0193a6f2-0000-7000-8000-000000000012", "Andi", "2468") }],
    });
    await engine.refreshData();
    expect(engine.snapshot().staff.map((x) => x.display_name)).toEqual(["Andi", "Budi", "Sari"]);
  });
});
