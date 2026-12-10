import { describe, expect, test } from "bun:test";
import { computeOrder } from "@pos/contracts";
import { moneyCharges } from "../../cashier/pricing";
import { acceptBill, billLabel, prepaidOf, shippingFees, toBillLine, waiting } from "./logic.js";
import { LINK_MUTATION, readStorefrontOrder, STOREFRONT_ORDERS_TABLE } from "./rows.js";

const data = (over: Record<string, unknown> = {}) => ({
  outlet_id: "o1",
  code: "TKM2NA3F",
  fulfillment: "courier",
  pay_method: "qris",
  payment_status: "paid",
  goods_total: 55500,
  bill_id: "b1",
  intent_id: "i1",
  intent_method: "qris",
  created_at: "2026-12-10T10:00:00Z",
  lines: [
    {
      id: "l1",
      variant_id: "v1",
      product_id: "p1",
      product_name: "Kopi",
      variant_name: "",
      category_id: null,
      qty: 2,
      unit_price: 15000,
      tax_exempt: false,
    },
  ],
  ...over,
});
const order = (over: Record<string, unknown> = {}) => {
  const r = readStorefrontOrder("s1", data(over));
  if (!r) throw new Error("fixture must read");
  return r;
};

describe("reading the entity", () => {
  test("a good order is read as is", () => {
    const o = order();
    expect(o.bill_id).toBe("b1");
    expect(o.lines[0]?.qty).toBe(2);
  });
  test("a half-read order is dropped, and buyer data is not a field", () => {
    expect(readStorefrontOrder("s1", data({ lines: [] }))).toBeNull();
    expect(readStorefrontOrder("s1", data({ goods_total: 1.5 }))).toBeNull();
    expect(readStorefrontOrder("s1", data({ bill_id: undefined }))).toBeNull();
    expect("recipient" in order()).toBe(false);
  });
});

describe("the bill", () => {
  test("lines keep the server's price, in thousandths", () => {
    const l = order().lines[0];
    if (!l) throw new Error("line");
    expect(toBillLine(l).qty_milli).toBe(2000);
    expect(toBillLine(l).unit_price).toBe(15000);
  });
  test("accepting names the bill the server fixed and queues the link after it", () => {
    const bill = acceptBill(order(), new Date("2026-12-10T10:05:00Z"));
    expect(bill.orderId).toBe("b1");
    const extra = bill.extra?.("b1", "m1");
    expect(extra?.mutations?.[0]).toEqual({
      type: LINK_MUTATION,
      actor_id: "m1",
      payload: { storefront_order_id: "s1", order_id: "b1" },
    });
    expect(extra?.puts?.[0]?.table).toBe(STOREFRONT_ORDERS_TABLE);
    expect(extra?.puts?.[0]?.row.archived_at).toBeTruthy();
  });
  test("a paid order's QRIS is counted at the till, an unpaid one is not", () => {
    expect(prepaidOf([order()], "b1")).toEqual({ intent_id: "i1", amount: 55500, method_code: "qris" });
    expect(prepaidOf([order({ payment_status: "unpaid", intent_id: null })], "b1")).toBeNull();
    expect(prepaidOf([order()], "other")).toBeNull();
  });
});

describe("shipping on the bill", () => {
  const shipped = () => order({ fulfillment: "courier", shipping_fee: 12000, total: 67500 });
  test("the shipping fee is a fixed, non-taxable, order-level fee; pickup has none", () => {
    expect(shippingFees(shipped())).toEqual([
      { name: "Ongkir", kind: "amount", value: 12000, after_rounding: true },
    ]);
    expect(acceptBill(shipped(), new Date()).extraFees).toEqual([
      { name: "Ongkir", kind: "amount", value: 12000, after_rounding: true },
    ]);
    expect(shippingFees(order())).toEqual([]);
  });
  test("the QRIS claim is the whole total, goods plus shipping", () => {
    expect(prepaidOf([shipped()], "b1")?.amount).toBe(67500);
  });
  test("a total that is not goods plus shipping is not read", () => {
    expect(readStorefrontOrder("s1", data({ shipping_fee: 12000, total: 55500 }))).toBeNull();
  });
});

describe("the list", () => {
  test("archived and other-outlet orders are hidden, oldest first", () => {
    const a = order({ created_at: "2026-12-10T11:00:00Z" });
    const b = { ...order(), id: "s2", created_at: "2026-12-10T09:00:00Z" };
    const c = { ...order(), id: "s3", archived_at: "x" };
    const d = { ...order(), id: "s4", outlet_id: "o2" };
    expect(waiting([a, b, c, d], "o1").map((r) => r.id)).toEqual(["s2", "s1"]);
    expect(billLabel(a)).toBe("Toko online TKM2NA3F");
  });
});

describe("the bill total is the order total", () => {
  // Rounding to the nearest Rp100 with a shipping fee of Rp12.345: goods 2 x 15.000 + 10% tax = 33.000, shipping after it.
  const pricing = {
    tax_rate_bp: 1000,
    tax_inclusive: false,
    tax_includes_service: false,
    service_charge_bp: 0,
    service_order_types: [],
    rounding_mode: "nearest",
    rounding_unit: 100,
  };
  test("the copy of the rates comes with the order and the bill is priced with it", () => {
    const o = order({
      fulfillment: "courier",
      goods_total: 33000,
      shipping_fee: 12345,
      total: 45345,
      pricing,
    });
    expect(o.pricing?.rounding_unit).toBe(100);
    const bill = acceptBill(o, new Date());
    expect(bill.pricing?.tax_rate_bp).toBe(1000);
    const p = { ...(bill.pricing as NonNullable<typeof bill.pricing>) };
    p.fees = bill.extraFees;
    const res = computeOrder({
      lines: bill.lines.map((l) => ({ unit_price: l.unit_price, qty_milli: l.qty_milli })),
      tax_rate_bp: p.tax_rate_bp,
      rounding_mode: p.rounding_mode,
      rounding_unit: p.rounding_unit,
      ...moneyCharges(p, "takeaway"),
    });
    expect(res.total).toBe(o.total);
  });
  test("an order without a copy has no pricing to carry", () => {
    expect(acceptBill(order(), new Date()).pricing).toBeUndefined();
  });
});
