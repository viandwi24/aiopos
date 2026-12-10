import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import type { Deps } from "./cart";
import { checkClose, checkMovement } from "./cash";
import { CashierEngine } from "./engine";
import { CASHIER, IDENTITY, product } from "./fixtures";
import { CashierRepository, META } from "./repository";
import { STAFF_TABLE } from "./staff";
import { openCashierStore } from "./store";

let seq = 0;
const deps: Deps = {
  id: () => `0193a6f2-6000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date("2026-12-09T03:00:00.000Z"),
};

const kopi = product(1, "Kopi", 20_000);

async function boot(permissions: string[] = []) {
  const store = await openCashierStore(new IDBFactory());
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.session, CASHIER);
  await store.setMeta(META.settings, { tax_rate_bp: 0 });
  await store.write({
    puts: [
      { table: "products", row: { id: kopi.id, name: kopi.name, category_id: null, kind: "item" } },
      {
        table: "product_variants",
        row: { ...kopi.variants[0], product_id: kopi.id },
      },
      {
        table: STAFF_TABLE,
        row: {
          id: CASHIER.membership_id,
          display_name: CASHIER.display_name,
          role: "cashier",
          pin_hash: "$argon2id$x",
          pin_length: 4,
          permissions,
          discount_limit_bp: 0,
        },
      },
    ],
  });
  let drawer = 0;
  const engine = new CashierEngine(new CashierRepository(store), deps, { onDrawerChanged: () => drawer++ });
  await engine.init();
  return { engine, store, drawerCalls: () => drawer };
}

const mutations = async (store: Awaited<ReturnType<typeof boot>>["store"]) =>
  (await store.pendingMutations()).map((m) => ({ type: m.type, payload: m.payload }));

describe("rules shared with the server", () => {
  test("cash in/out amount, category and note", () => {
    const ok = { kind: "pay_in", amount: 10_000, category: "receh", note: "" } as const;
    expect(checkMovement(ok)).toBeNull();
    expect(checkMovement({ ...ok, amount: 0 })).toBe("amount");
    expect(checkMovement({ ...ok, amount: 2_000_000_001 })).toBe("amount");
    expect(checkMovement({ ...ok, amount: 10.5 })).toBe("amount");
    expect(checkMovement({ ...ok, category: "lainnya" })).toBe("note_required");
    expect(checkMovement({ ...ok, category: "lainnya", note: "  " })).toBe("note_required");
    expect(checkMovement({ ...ok, category: "lainnya", note: "es batu" })).toBeNull();
    expect(checkMovement({ ...ok, note: "x".repeat(501) })).toBe("note_too_long");
  });

  test("counted cash may be zero, never negative", () => {
    expect(checkClose(0, "")).toBeNull();
    expect(checkClose(-1, "")).toBe("amount");
  });
});

describe("shift from the shift menu", () => {
  test("opening before the first sale writes one shift.open; Bayar then goes straight to the amount", async () => {
    const { engine, store } = await boot();
    expect(await engine.startShift(150_000)).toBe("ok");
    expect(engine.snapshot().shift).toMatchObject({ status: "open", opening_cash: 150_000 });
    engine.tap(kopi.id);
    await engine.startPay();
    expect(engine.snapshot().pay.step).toBe("cash");
    expect((await mutations(store)).map((m) => m.type)).toEqual(["shift.open"]);
  });

  test("opening cash over the server's Rp2 miliar cap is refused and writes nothing", async () => {
    const { engine, store } = await boot();
    expect(await engine.startShift(2_000_000_001)).toBe("invalid");
    engine.tap(kopi.id);
    await engine.startPay();
    await engine.openShift(3_000_000_000);
    expect(engine.snapshot().shift).toBeNull();
    expect(await mutations(store)).toEqual([]);
  });

  test("not while a payment is open", async () => {
    const { engine } = await boot();
    engine.tap(kopi.id);
    await engine.startPay();
    expect(await engine.startShift(0)).toBe("busy");
  });
});

describe("cash in and out (CORE-26)", () => {
  test("cash in needs an open shift, then writes one cash.movement with the server's fields", async () => {
    const { engine, store, drawerCalls } = await boot();
    const input = { kind: "pay_in", amount: 50_000, category: "receh", note: " dari bank " } as const;
    expect(await engine.recordCash(input)).toBe("no_shift");
    await engine.startShift(100_000);
    expect(await engine.recordCash(input)).toBe("ok");
    const [, move] = await mutations(store);
    const shiftId = engine.snapshot().shift?.id;
    expect(move.type).toBe("cash.movement");
    expect(move.payload).toEqual({
      id: expect.any(String),
      shift_id: shiftId,
      kind: "pay_in",
      amount: 50_000,
      category: "receh",
      note: "dari bank",
      created_at: "2026-12-09T03:00:00.000Z",
    });
    expect((await store.list("cash_movements")).length).toBe(1);
    expect(drawerCalls()).toBe(1);
  });

  test("cash out without cash.pay_out asks for approval and writes nothing", async () => {
    const { engine, store } = await boot();
    await engine.startShift(100_000);
    const out = { kind: "pay_out", amount: 20_000, category: "belanja", note: "es batu" } as const;
    expect(await engine.recordCash(out)).toBe("needs_approval");
    expect((await mutations(store)).map((m) => m.type)).toEqual(["shift.open"]);
  });

  test("cash out with cash.pay_out is written", async () => {
    const { engine, store } = await boot(["cash.pay_out"]);
    await engine.startShift(100_000);
    const out = { kind: "pay_out", amount: 20_000, category: "belanja", note: "es batu" } as const;
    expect(await engine.recordCash(out)).toBe("ok");
    expect((await mutations(store)).map((m) => m.type)).toEqual(["shift.open", "cash.movement"]);
  });

  test("an invalid entry is refused before anything is written", async () => {
    const { engine, store } = await boot(["cash.pay_out"]);
    await engine.startShift(0);
    expect(await engine.recordCash({ kind: "pay_in", amount: 1000, category: "lainnya", note: "" })).toBe(
      "invalid",
    );
    expect(await store.count("cash_movements")).toBe(0);
  });
});

describe("blind close (CORE-27)", () => {
  test("only the counted cash is sent; the shift is gone and the cart stays", async () => {
    const { engine, store } = await boot();
    await engine.startShift(100_000);
    engine.tap(kopi.id);
    const shiftId = engine.snapshot().shift?.id;
    expect(await engine.closeShift(245_000, " kurang receh ")).toBe("ok");
    expect(engine.snapshot().shift).toBeNull();
    expect(engine.snapshot().cart?.lines.length).toBe(1);
    const close = (await mutations(store)).find((m) => m.type === "shift.close");
    expect(close?.payload).toEqual({
      shift_id: shiftId,
      closed_at: "2026-12-09T03:00:00.000Z",
      counted_cash: 245_000,
      close_note: "kurang receh",
    });
    expect(Object.keys(close?.payload ?? {})).not.toContain("expected_cash");
    const [row] = await store.list("shifts");
    expect(row).toMatchObject({ status: "closed", counted_cash: 245_000, closed_by: CASHIER.membership_id });
  });

  test("after closing, Bayar asks for a new shift", async () => {
    const { engine } = await boot();
    await engine.startShift(0);
    await engine.closeShift(0);
    engine.tap(kopi.id);
    await engine.startPay();
    expect(engine.snapshot().pay.step).toBe("shift");
  });

  test("no shift, nothing to close", async () => {
    const { engine, store } = await boot();
    expect(await engine.closeShift(0)).toBe("no_shift");
    expect(await store.outboxSize()).toBe(0);
  });

  test("a movement after another tab closed the shift is not written", async () => {
    const { engine, store } = await boot();
    await engine.startShift(0);
    const other = new CashierEngine(new CashierRepository(store), deps);
    await other.init();
    await other.closeShift(0);
    expect(await engine.recordCash({ kind: "pay_in", amount: 1000, category: "receh", note: "" })).toBe(
      "no_shift",
    );
    expect(engine.snapshot().shift).toBeNull();
    expect(await store.count("cash_movements")).toBe(0);
  });
});

describe("manual lock", () => {
  test("Kunci layar keeps the cart and asks for the PIN", async () => {
    const { engine } = await boot();
    engine.tap(kopi.id);
    expect(await engine.lock("manual")).toBe(true);
    expect(engine.snapshot()).toMatchObject({ status: "blocked", blocked: "locked", lockReason: "manual" });
  });
});
