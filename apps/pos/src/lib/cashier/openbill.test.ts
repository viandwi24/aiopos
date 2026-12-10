import { describe, expect, test } from "bun:test";
import type { Mutation } from "@pos/sync";
import { setNote, setQty, totals } from "./cart";
import { IDENTITY, NO_TAX } from "./fixtures";
import {
  billChanges,
  billDirty,
  billToCart,
  billTotals,
  cleanLabel,
  heldElsewhere,
  milliText,
  type OpenBill,
  overlay,
  readOpenBill,
  rebase,
  toMilli,
} from "./openbill";
import { noticesFrom } from "./openbill-repo";

const BILL = "0193a6f2-2000-7000-8000-000000000001";
const L1 = "0193a6f2-2000-7000-8000-000000000011";
const L2 = "0193a6f2-2000-7000-8000-000000000012";
const L3 = "0193a6f2-2000-7000-8000-000000000013";

const serverBill = (over: Record<string, unknown> = {}) => ({
  id: BILL,
  number: "KMG-K2-261209-0003",
  label: "Meja 7",
  status: "open",
  order_type: "dine_in",
  device_id: "k2",
  ...NO_TAX,
  rounding_adjust: 0,
  paid_total: 0,
  version: 1,
  created_by: "m1",
  created_at: "2026-12-09T03:00:00Z",
  claim: null,
  lines: [
    { id: L1, variant_id: "v1", product_name: "Kopi", qty: 2, unit_price: 18_000, note: "" },
    { id: L2, variant_id: "v2", product_name: "Roti", qty: 1, unit_price: 12_000, note: "hangat" },
  ],
  payments: [],
  ...over,
});

const bill = (over: Record<string, unknown> = {}): OpenBill => readOpenBill(serverBill(over)) as OpenBill;
const catalog = { categories: [], products: [] };

const mutation = (type: Mutation["type"], payload: Record<string, unknown>): Mutation =>
  ({
    mutation_id: `m-${type}`,
    device_seq: 1,
    type,
    payload,
    actor_id: "m1",
    created_at: "2026-12-09T03:05:00Z",
  }) as unknown as Mutation;

describe("open bill rows", () => {
  test("decimal quantities to thousandths and back", () => {
    expect(toMilli(2)).toBe(2000);
    expect(toMilli("1.25")).toBe(1250);
    expect(toMilli("1.2505")).toBeNull();
    expect(milliText(3000)).toBe("3");
    expect(milliText(1250)).toBe("1.25");
  });

  test("reads the pulled entity and computes its total like the server", () => {
    const b = bill();
    expect(b.lines.map((l) => l.qty_milli)).toEqual([2000, 1000]);
    expect(billTotals(b).total).toBe(48_000);
  });

  test("a row that cannot be read is null, never a guess", () => {
    expect(readOpenBill({ id: BILL })).toBeNull();
    expect(readOpenBill(serverBill({ tax_rate_bp: "11" }))).toBeNull();
  });

  test("another device's hold blocks paying until it runs out", () => {
    const b = bill({ claim: { device_id: "k2", device_code: "K2", expires_at: "2026-12-09T03:02:00Z" } });
    expect(heldElsewhere(b, "k1", new Date("2026-12-09T03:01:00Z"))).toBe(true);
    expect(heldElsewhere(b, "k2", new Date("2026-12-09T03:01:00Z"))).toBe(false);
    expect(heldElsewhere(b, "k1", new Date("2026-12-09T03:03:00Z"))).toBe(false);
  });

  test("labels are trimmed and required", () => {
    expect(cleanLabel("  Meja 7 ")).toBe("Meja 7");
    expect(cleanLabel("   ")).toBeNull();
    expect(cleanLabel("x".repeat(201))).toBeNull();
  });
});

describe("the outbox over the server's state", () => {
  test("pending adds, quantities, labels and part payments show at once", () => {
    const shown = overlay(bill(), [
      mutation("order.lines_changed", {
        order_id: BILL,
        ops: [
          { op: "add", line: { id: L3, variant_id: "v3", product_name: "Teh", qty: 1, unit_price: 8_000 } },
          { op: "qty", line_id: L1, qty: "3" },
          { op: "label", label: "Meja 8" },
        ],
      }),
      mutation("order.add_payment", {
        order_id: BILL,
        payment: { id: "p1", method_code: "cash", amount: 10_000 },
      }),
    ]);
    expect(shown?.label).toBe("Meja 8");
    expect(shown?.lines.map((l) => [l.id, l.qty_milli])).toEqual([
      [L1, 3000],
      [L2, 1000],
      [L3, 1000],
    ]);
    expect(shown?.paid_total).toBe(10_000);
  });

  test("a pending payment, split or whole void closes the bill here; a line void removes the line", () => {
    expect(overlay(bill(), [mutation("order.complete", { order: { id: BILL } })])).toBeNull();
    expect(overlay(bill(), [mutation("order.split", { order_id: BILL })])).toBeNull();
    expect(overlay(bill(), [mutation("order.void", { order_id: BILL })])).toBeNull();
    const one = overlay(bill(), [mutation("order.void", { order_id: BILL, line_ids: [L2] })]);
    expect(one?.lines.map((l) => l.id)).toEqual([L1]);
  });

  test("mutations of other bills change nothing", () => {
    expect(overlay(bill(), [mutation("order.void", { order_id: "other" })])).toEqual(bill());
  });
});

describe("a bill on the sale screen", () => {
  test("keeps the bill's id, number and rates, so paying is order.complete of the same order", () => {
    const cart = billToCart(bill(), IDENTITY, catalog);
    expect(cart.id).toBe(BILL);
    expect(cart.number).toBe("KMG-K2-261209-0003");
    expect(totals(cart).total).toBe(48_000);
    expect(billDirty(cart)).toBe(false);
  });

  test("changes become per-line operations; a lower quantity is a decrease that needs a reason", () => {
    let cart = billToCart(bill(), IDENTITY, catalog);
    cart = setQty(cart, L1, 1000);
    cart = setNote(cart, L2, "dingin");
    cart = { ...cart, open: cart.open ? { ...cart.open, label: "Meja 9" } : undefined };
    const c = billChanges(cart, "2026-12-09T03:06:00Z", "salah input");
    expect(c.decreased).toEqual([L1]);
    expect(c.ops).toEqual([
      { op: "qty", line_id: L1, qty: "1", reason: "salah input", at: "2026-12-09T03:06:00Z" },
      { op: "note", line_id: L2, note: "dingin", at: "2026-12-09T03:06:00Z" },
      { op: "label", label: "Meja 9", at: "2026-12-09T03:06:00Z" },
    ]);
  });

  test("an increase needs no reason", () => {
    const cart = setQty(billToCart(bill(), IDENTITY, catalog), L1, 4000);
    const c = billChanges(cart, "t");
    expect(c.decreased).toEqual([]);
    expect(c.ops).toEqual([{ op: "qty", line_id: L1, qty: "4", at: "t" }]);
  });

  test("rebase takes another device's lines and keeps this device's own edits", () => {
    let cart = billToCart(bill(), IDENTITY, catalog);
    cart = setQty(cart, L1, 5000);
    const server = bill({
      lines: [
        { id: L1, variant_id: "v1", product_name: "Kopi", qty: 3, unit_price: 18_000 },
        { id: L3, variant_id: "v3", product_name: "Teh", qty: 1, unit_price: 8_000 },
      ],
      paid_total: 5_000,
    });
    const next = rebase(cart, server, catalog);
    expect(next.lines.map((l) => [l.id, l.qty_milli])).toEqual([
      [L1, 5000],
      [L3, 1000],
    ]);
    expect(next.open?.paid_total).toBe(5_000);
    expect(next.open?.base[L1].qty_milli).toBe(3000);
  });
});

describe("push answers the cashier hears about", () => {
  test("stale, moved, rejected and double payment", () => {
    const m = mutation("order.lines_changed", { order_id: BILL, ops: [] });
    const list = noticesFrom([
      { mutation: m, result: "applied", stale_line_ids: [L1] },
      { mutation: { ...m, mutation_id: "b" }, result: "applied", moved_to_order_id: "x" },
      { mutation: { ...m, mutation_id: "c" }, result: "rejected", code: "reason_required" },
      {
        mutation: { ...m, mutation_id: "d", type: "order.complete" },
        result: "needs_review",
        code: "double_payment",
      },
      { mutation: { ...m, mutation_id: "e" }, result: "applied" },
    ]);
    expect(list.map((n) => [n.kind, n.code ?? "", n.order_id])).toEqual([
      ["stale", "", BILL],
      ["moved", "", BILL],
      ["rejected", "reason_required", BILL],
      ["review", "double_payment", BILL],
    ]);
  });
});
