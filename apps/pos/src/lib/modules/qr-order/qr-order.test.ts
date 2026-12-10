import { describe, expect, test } from "bun:test";
import { acceptBill, billLabel, prepaidOf, rejectMutation, STALE_MS, toBillLine, waiting } from "./logic.js";
import { QR_ORDERS_TABLE, readQrOrder } from "./rows.js";

const line = {
  id: "l1",
  variant_id: "v1",
  product_id: "p1",
  product_name: "Kopi",
  variant_name: "Besar",
  category_id: null,
  qty: 2,
  unit_price: 20000,
  modifiers: [{ group_id: "g", group_name: "Ukuran", modifier_id: "m", name: "Large", price_delta: 3000 }],
  modifiers_total: 3000,
  tax_exempt: false,
  note: "tanpa es",
};
const data = {
  outlet_id: "o1",
  table_id: "t1",
  table_name: "Meja 3",
  customer_name: "Rani",
  note: "",
  subtotal: 46000,
  created_at: "2026-12-09T10:00:00Z",
  lines: [line],
};
const order = () => {
  const r = readQrOrder("q1", data);
  if (!r) throw new Error("fixture must read");
  return r;
};

describe("reading the entity", () => {
  test("a good order is read as is", () => {
    const o = order();
    expect(o.lines[0]?.qty).toBe(2);
    expect(o.table_name).toBe("Meja 3");
  });
  test("a half-read order is never shown", () => {
    expect(readQrOrder("q", { ...data, lines: [{ ...line, qty: 0 }] })).toBeNull();
    expect(readQrOrder("q", { ...data, lines: [] })).toBeNull();
    expect(readQrOrder("q", { ...data, subtotal: 1.5 })).toBeNull();
    expect(readQrOrder("q", null)).toBeNull();
  });
});

describe("waiting", () => {
  const now = new Date("2026-12-09T10:30:00Z");
  test("hides archived, other outlets and requests older than two hours; oldest first", () => {
    const a = { ...order(), id: "a", created_at: "2026-12-09T10:10:00Z" };
    const b = { ...order(), id: "b", created_at: "2026-12-09T10:05:00Z" };
    const old = {
      ...order(),
      id: "old",
      created_at: new Date(now.getTime() - STALE_MS - 1000).toISOString(),
    };
    const done = { ...order(), id: "done", archived_at: "2026-12-09T10:20:00Z" };
    const other = { ...order(), id: "other", outlet_id: "o2" };
    expect(waiting([a, b, old, done, other], now, "o1").map((r) => r.id)).toEqual(["b", "a"]);
  });
});

describe("accepting", () => {
  test("the label has the table and the guest", () => {
    expect(billLabel(order())).toBe("Meja 3 · Rani");
    expect(billLabel({ ...order(), customer_name: "" })).toBe("Meja 3");
  });
  test("lines keep the server's price, in thousandths", () => {
    const l = toBillLine(line);
    expect(l.qty_milli).toBe(2000);
    expect(l.unit_price).toBe(20000);
    expect(l.modifiers?.[0]?.price_delta).toBe(3000);
    expect(l.note).toBe("tanpa es");
  });
  test("bill, table and decision go out together, in the order the server needs", () => {
    const b = acceptBill(order(), new Date("2026-12-09T10:31:00Z"));
    expect(b.orderType).toBe("dine_in");
    const extra = b.extra?.("bill-1", "actor-1");
    expect(extra?.mutations?.map((m) => m.type)).toEqual(["fnb.tables.set", "fnb.qr_order.resolve"]);
    expect(extra?.mutations?.[0]?.payload).toEqual({ order_id: "bill-1", table_ids: ["t1"] });
    expect(extra?.mutations?.[1]?.payload).toEqual({
      qr_order_id: "q1",
      decision: "accept",
      order_id: "bill-1",
    });
    expect(extra?.puts?.[0]?.table).toBe(QR_ORDERS_TABLE);
    expect(extra?.puts?.[0]?.row.archived_at).toBe("2026-12-09T10:31:00.000Z");
  });
});

describe("rejecting", () => {
  test("a reason is optional and capped", () => {
    expect(rejectMutation(order(), "a", "").payload).toEqual({ qr_order_id: "q1", decision: "reject" });
    const long = rejectMutation(order(), "a", "x".repeat(500)).payload as { reason: string };
    expect(long.reason.length).toBe(200);
  });
});

describe("a kiosk order (PKG-02): no table", () => {
  const kiosk = () => {
    const r = readQrOrder("q2", { ...data, table_id: null, table_name: "Kios K3-005", customer_name: "" });
    if (!r) throw new Error("a kiosk order must read");
    return r;
  };
  test("a null table is read; a missing key is a broken row", () => {
    expect(kiosk().table_id).toBeNull();
    const { table_id: _gone, ...rest } = data;
    expect(readQrOrder("q3", rest)).toBeNull();
  });
  test("accepting makes a counter bill and sends no table, only the decision", () => {
    const b = acceptBill(kiosk(), new Date("2026-12-09T10:31:00Z"));
    expect(b.label).toBe("Kios K3-005");
    expect(b.orderType).toBe("takeaway");
    const mutations = b.extra?.("order-1", "m1")?.mutations ?? [];
    expect(mutations.map((m) => m.type)).toEqual(["fnb.qr_order.resolve"]);
  });
});

describe("a paid order (pay now, PAR-11)", () => {
  const pay = { bill_id: "bill-9", intent_id: "intent-9", method_code: "qris", total: 51000 };
  const paid = () => {
    const r = readQrOrder("q9", { ...data, pay });
    if (!r) throw new Error("a paid order must read");
    return r;
  };
  test("the pay block is read; an order without one stays an ordinary order", () => {
    expect(paid().pay).toEqual(pay);
    expect(order().pay).toBeNull();
  });
  test("a broken pay block is a broken row, never an order the guest paid for that loses its money", () => {
    expect(readQrOrder("q", { ...data, pay: { ...pay, total: 0 } })).toBeNull();
    expect(readQrOrder("q", { ...data, pay: { ...pay, intent_id: "" } })).toBeNull();
    expect(readQrOrder("q", { ...data, pay: "paid" })).toBeNull();
  });
  test("accepting makes the bill with the id the server fixed, and still sends bill, table and decision", () => {
    const b = acceptBill(paid(), new Date("2026-12-09T10:31:00Z"));
    expect(b.orderId).toBe("bill-9");
    const extra = b.extra?.("bill-9", "actor-1");
    expect(extra?.mutations?.[1]?.payload).toEqual({
      qr_order_id: "q9",
      decision: "accept",
      order_id: "bill-9",
    });
    // An order paid at the till keeps the bill id of the device.
    expect(acceptBill(order(), new Date()).orderId).toBeUndefined();
  });
  test("the payment screen finds the paid QRIS of the bill, and nothing for any other bill", () => {
    const accepted = { ...paid(), archived_at: "2026-12-09T10:31:00.000Z" };
    expect(prepaidOf([order(), accepted], "bill-9")).toEqual({
      intent_id: "intent-9",
      amount: 51000,
      method_code: "qris",
    });
    expect(prepaidOf([order(), accepted], "other-bill")).toBeNull();
    expect(prepaidOf([], "bill-9")).toBeNull();
  });
});
