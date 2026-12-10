import { afterEach, describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import type { Deps } from "../../cashier/cart";
import { CashierEngine } from "../../cashier/engine";
import { CASHIER, IDENTITY } from "../../cashier/fixtures";
import { payProblem } from "../../cashier/pay-guards";
import { CashierRepository, inPageLocks, META } from "../../cashier/repository";
import { saleMutations } from "../../cashier/sale-hooks";
import { openCashierStore } from "../../cashier/store";
import { registry } from "../index";
import "./hook";
import { checkSerial, luhnValid, normalizeSerial, pickSerial, serialsNeeded } from "./logic";
import { IMEI_KEY, readImeiUnit, readImeiVariant } from "./rows";
import { availableOf, clearImei, picksOf, setImei, setPicks } from "./state";

let seq = 0;
const deps: Deps = {
  id: () => `0193a6f2-6000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date("2026-12-09T03:00:00.000Z"),
};

const A = "490154203237518";
const B = "356938035643809";

async function boot() {
  const store = await openCashierStore(new IDBFactory());
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.settings, { tax_rate_bp: 0, shift_required: false });
  await store.setMeta(META.session, CASHIER);
  await store.write({
    puts: [
      { table: "products", row: { id: "p1", name: "Ponsel", category_id: null, kind: "item" } },
      {
        table: "product_variants",
        row: {
          id: "v1",
          product_id: "p1",
          name: "128GB",
          sku: "P",
          barcode: null,
          price: 2_000_000,
          is_default: true,
        },
      },
    ],
  });
  const engine = new CashierEngine(new CashierRepository(store, inPageLocks()), deps, {}, null);
  await engine.init();
  return engine;
}

function loadModule() {
  setImei(
    [{ id: "v1", kind: "imei" }],
    [
      { id: "u1", variant_id: "v1", serial: A },
      { id: "u2", variant_id: "v1", serial: B },
    ],
  );
}

afterEach(() => {
  registry.setActive([]);
  clearImei();
});

describe("serial rules (shared with the server)", () => {
  test("Luhn and the IMEI format", () => {
    expect(luhnValid(A)).toBe(true);
    expect(luhnValid("490154203237519")).toBe(false);
    expect(luhnValid("")).toBe(false);
    expect(checkSerial("imei", A)).toBeNull();
    expect(checkSerial("imei", "490154203237519")).toBe("bad_check_digit");
    expect(checkSerial("imei", "12345")).toBe("invalid_format");
    expect(checkSerial("serial", "SN-0001/A")).toBeNull();
    expect(checkSerial("serial", "AB")).toBe("invalid_format");
    expect(normalizeSerial(" sn 00 01\t")).toBe("SN0001");
    expect(serialsNeeded(2000)).toBe(2);
    expect(serialsNeeded(1500)).toBe(0);
  });

  test("picking: known, repeated, full, taken elsewhere, unknown", () => {
    const avail = new Set([A, B]);
    const none = new Set<string>();
    expect(pickSerial("imei", ` ${A} `, [], 2, avail, none)).toEqual({ ok: true, serials: [A] });
    expect(pickSerial("imei", A, [A], 2, avail, none)).toEqual({ ok: true, serials: [A] }); // a repeat changes nothing
    expect(pickSerial("imei", B, [A], 1, avail, none)).toEqual({ ok: false, why: "full" });
    expect(pickSerial("imei", B, [], 1, avail, new Set([B]))).toEqual({ ok: false, why: "taken" });
    expect(pickSerial("imei", "353879234252633", [], 1, avail, none)).toEqual({ ok: false, why: "unknown" });
    expect(pickSerial("imei", "123", [], 1, avail, none)).toEqual({ ok: false, why: "invalid_format" });
  });

  test("entity rows", () => {
    expect(readImeiVariant("v1", { kind: "imei" })).toEqual({ id: "v1", kind: "imei", archived_at: null });
    expect(readImeiVariant("v1", { kind: "x" })).toBeNull();
    expect(readImeiUnit("u1", { variant_id: "v1", serial: A })?.serial).toBe(A);
    expect(readImeiUnit("u1", { serial: A })).toBeNull();
  });
});

describe("retail.imei off: the cashier is unchanged", () => {
  test("a serialized variant sells like any other and queues no extra mutation", async () => {
    loadModule(); // the data exists, the module is off: its chunk would not even load
    const e = await boot();
    expect(e.tap("p1")).toBe("added");
    expect(saleMutations(e.snapshot().cart as never)).toEqual([]);
  });
});

describe("retail.imei on", () => {
  test("a sale names the picked serials; an unpicked serialized line is still named (empty) for the server to flag", async () => {
    registry.setActive([IMEI_KEY]);
    loadModule();
    const e = await boot();
    expect(e.tap("p1")).toBe("added"); // no extra tap: the serials are chosen under the line, not before it
    const cart = e.snapshot().cart as NonNullable<ReturnType<CashierEngine["snapshot"]>["cart"]>;
    const line = cart.lines[0];
    expect(line).toBeDefined();
    const id = line?.id as string;
    expect(saleMutations(cart)).toEqual([
      { type: "retail.imei.lines", payload: { order_id: cart.id, lines: [{ line_id: id, serials: [] }] } },
    ]);
    setPicks(id, [A]);
    expect(picksOf(id)).toEqual([A]);
    const [m] = saleMutations(cart);
    expect(m?.payload).toEqual({ order_id: cart.id, lines: [{ line_id: id, serials: [A] }] });
    // The sold number leaves the pick list at once, so the same tablet cannot sell it twice in a row.
    expect([...availableOf("v1")]).toEqual([B]);
  });
});

describe("pay guard", () => {
  test("off: Bayar is not blocked; on: blocked until every serialized line has its numbers", async () => {
    loadModule();
    const e = await boot();
    e.tap("p1");
    const cart = e.snapshot().cart as NonNullable<ReturnType<CashierEngine["snapshot"]>["cart"]>;
    const id = cart.lines[0]?.id as string;
    expect(payProblem(cart)).toBeNull(); // module off
    registry.setActive([IMEI_KEY]);
    expect(payProblem(cart)).toEqual({
      message: "Isi nomor seri untuk 1 barang sebelum membayar.",
      lineIds: [id],
    });
    setPicks(id, [A]);
    expect(payProblem(cart)).toBeNull();
  });

  test("startPay stops with a notice and opens no payment screen", async () => {
    registry.setActive([IMEI_KEY]);
    loadModule();
    const e = await boot();
    e.tap("p1");
    await e.startPay();
    expect(e.snapshot().pay.step).toBe("closed");
    expect(e.snapshot().notice).toEqual({
      kind: "pay_blocked",
      message: "Isi nomor seri untuk 1 barang sebelum membayar.",
    });
  });
});
