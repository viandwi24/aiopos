import { describe, expect, test } from "bun:test";
import {
  add,
  change,
  count,
  dayOf,
  EMPTY_CART,
  expired,
  IDLE_MS,
  MAX_QTY,
  nextLabel,
  orderLabel,
  submitMutation,
  subtotal,
} from "./kiosk";

const kopi = { product_id: "p1", variant_id: "v1", name: "Kopi", variant_name: "", unit_price: 18_000 };

describe("kiosk cart", () => {
  test("the same variant, options and note is one line", () => {
    let c = add(EMPTY_CART, kopi);
    c = add(c, kopi);
    expect(c.lines).toHaveLength(1);
    expect(c.lines[0]?.qty).toBe(2);
    c = add(c, { ...kopi, modifier_ids: ["m1"], modifiers_total: 3000 });
    expect(c.lines).toHaveLength(2);
    expect(count(c)).toBe(3);
  });
  test("option order does not make a new line", () => {
    const a = add(EMPTY_CART, { ...kopi, modifier_ids: ["a", "b"] });
    expect(add(a, { ...kopi, modifier_ids: ["b", "a"] }).lines).toHaveLength(1);
  });
  test("quantity is capped, and zero removes the line", () => {
    let c = add(EMPTY_CART, kopi);
    c = change(c, c.lines[0]?.key ?? "", 100);
    expect(c.lines[0]?.qty).toBe(MAX_QTY);
    expect(change(c, c.lines[0]?.key ?? "", -MAX_QTY).lines).toHaveLength(0);
  });
  test("the on-screen sum is computeOrder's, options included", () => {
    let c = add(EMPTY_CART, { ...kopi, modifier_ids: ["m1"], modifiers_total: 3000 });
    c = add(c, { ...kopi, modifier_ids: ["m1"], modifiers_total: 3000 });
    expect(subtotal(c)).toBe(42_000);
  });
});

describe("kiosk.order.submit", () => {
  test("no price goes to the server; the actor is the device", () => {
    const c = add(add(EMPTY_CART, kopi), {
      ...kopi,
      variant_id: "v2",
      modifier_ids: ["m1"],
      note: "less ice",
    });
    const m = submitMutation(c, "id1", "K3-005", "dev1");
    expect(m.type).toBe("kiosk.order.submit");
    expect(m.actor_id).toBe("dev1");
    expect(m.payload).toEqual({
      id: "id1",
      label: "K3-005",
      lines: [
        { variant_id: "v1", qty: 1 },
        { variant_id: "v2", qty: 1, modifier_ids: ["m1"], note: "less ice" },
      ],
    });
    expect(JSON.stringify(m.payload)).not.toContain("price");
  });
});

describe("label and idle", () => {
  test("K3-005 style, the counter restarts each day", () => {
    expect(orderLabel("K3", 4)).toBe("K3-005");
    const day1 = new Date(2026, 11, 8, 9, 0);
    const a = nextLabel(null, "K3", day1);
    expect(a.label).toBe("K3-001");
    const b = nextLabel(a.counter, "K3", day1);
    expect(b.label).toBe("K3-002");
    expect(nextLabel(b.counter, "K3", new Date(2026, 11, 9, 9, 0)).label).toBe("K3-001");
    expect(dayOf(day1)).toBe("2026-12-08");
  });
  test("20 seconds without a touch", () => {
    expect(expired(0, IDLE_MS - 1)).toBe(false);
    expect(expired(0, IDLE_MS)).toBe(true);
  });
});
