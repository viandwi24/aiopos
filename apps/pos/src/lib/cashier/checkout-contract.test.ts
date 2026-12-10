import { describe, expect, test } from "bun:test";
import type { Deps } from "./cart";
import { completeCash } from "./checkout";
import { CASHIER, emptyCart, IDENTITY, line } from "./fixtures";
import type { Cart, Pricing, Shift } from "./types";

// What the tablet pushes as `order.complete` must be accepted by the server of #109. These checks repeat, in
// TypeScript, the rules of apps/api/internal/core/sales/payload.go (`parse`), so a drift shows here and not on
// the tablet. They do not replace the Go tests: the server stays the judge.

let n = 0;
const deps: Deps = {
  id: () => `0193a6f2-6000-7000-8000-${String(++n).padStart(12, "0")}`,
  now: () => new Date("2026-12-06T03:10:00.000Z"),
};
const SHIFT: Shift = {
  id: "0193a6f2-0000-7000-8000-0000000000aa",
  business_id: IDENTITY.business_id,
  outlet_id: IDENTITY.outlet_id,
  device_id: IDENTITY.device_id,
  status: "open",
  opened_by: CASHIER.membership_id,
  opened_at: "2026-12-06T02:00:00.000Z",
  opening_cash: 100_000,
};

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const NIL = "00000000-0000-0000-0000-000000000000";
const MAX_MONEY = 2_000_000_000;

type Obj = Record<string, unknown>;

/** The server's `parse`, for the fields a tablet fills. Returns the first problem, or null. */
function serverProblem(p: { order: Obj; lines: Obj[]; payments: Obj[] }): string | null {
  const o = p.order;
  if (typeof o.id !== "string" || !UUID.test(o.id) || o.id === NIL) return "order.id";
  for (const [key, want] of [
    ["business_id", IDENTITY.business_id],
    ["outlet_id", IDENTITY.outlet_id],
    ["device_id", IDENTITY.device_id],
  ] as const) {
    if (o[key] !== undefined && o[key] !== want) return `order.${key} is not this device's`;
  }
  const number = String(o.number ?? "").trim();
  if (number === "" || [...number].length > 40) return "order.number";
  if (!["pos", "kiosk", "qr", "online"].includes(String(o.channel ?? "pos"))) return "order.channel";
  if (o.order_type != null && !["dine_in", "takeaway", "delivery"].includes(String(o.order_type)))
    return "order.order_type";
  for (const k of ["tax_rate_bp", "service_charge_bp"]) {
    const v = o[k];
    if (typeof v !== "number" || v < 0 || v > 10_000) return `order.${k}`;
  }
  if (!["", "none", "down", "up", "nearest"].includes(String(o.rounding_mode ?? "")))
    return "order.rounding_mode";
  const unit = Number(o.rounding_unit ?? 0);
  if (unit < 0 || unit > 1_000_000) return "order.rounding_unit";
  if (typeof o.created_at !== "string" || Number.isNaN(Date.parse(o.created_at))) return "order.created_at";
  if (o.service_order_types !== undefined) {
    const t = o.service_order_types;
    if (!Array.isArray(t) || t.some((x) => typeof x !== "string")) return "order.service_order_types";
  }
  if (p.lines.length === 0 || p.lines.length > 500) return "lines count";
  for (const l of p.lines) {
    if (
      typeof l.id !== "string" ||
      !UUID.test(l.id) ||
      typeof l.variant_id !== "string" ||
      !UUID.test(l.variant_id)
    )
      return "line ids";
    if (l.order_id !== undefined && l.order_id !== o.id) return "line.order_id";
    if (l.status !== undefined && l.status !== "active") return "line.status";
    if (String(l.product_name ?? "").trim() === "") return "line.product_name";
    // Quantity: a decimal with at most three decimals, more than 0, at most 10,000, no exponent.
    const qty = String(l.qty);
    if (!/^\d{1,9}(\.\d{1,3})?$/.test(qty) || Number(qty) <= 0 || Number(qty) > 10_000)
      return `line.qty ${qty}`;
    const price = l.unit_price;
    if (typeof price !== "number" || !Number.isInteger(price) || price < 0 || price > MAX_MONEY)
      return "line.unit_price";
    for (const k of ["line_discount", "order_discount_alloc", "gross", "net"]) {
      const v = l[k];
      if (typeof v !== "number" || v < 0) return `line.${k}`;
    }
    if (l.modifiers !== undefined && !Array.isArray(l.modifiers)) return "line.modifiers";
  }
  if (p.payments.length === 0 || p.payments.length > 10) return "payments count";
  for (const pay of p.payments) {
    if (typeof pay.id !== "string" || !UUID.test(pay.id)) return "payment.id";
    if (pay.order_id !== undefined && pay.order_id !== o.id) return "payment.order_id";
    if (pay.status !== undefined && pay.status !== "captured") return "payment.status";
    if (pay.method_code !== "cash") return "payment.method_code";
    const amount = pay.amount;
    if (typeof amount !== "number" || amount <= 0 || amount > MAX_MONEY) return "payment.amount";
    for (const k of ["tendered", "change_due"]) {
      const v = pay[k];
      if (typeof v !== "number" || v < 0 || v > MAX_MONEY) return `payment.${k}`;
    }
  }
  return null;
}

function pay(cart: Cart, tendered: number, shift: Shift | null = SHIFT) {
  const done = completeCash(cart, shift, CASHIER, tendered, deps);
  if ("error" in done) throw new Error(done.error);
  return done;
}

const withLines = (pricing: Partial<Pricing>, ...lines: ReturnType<typeof line>[]): Cart => {
  const base = emptyCart();
  return { ...base, pricing: { ...base.pricing, ...pricing }, lines };
};

describe("the order.complete payload against the server's rules", () => {
  test("a plain cash sale", () => {
    const done = pay(withLines({}, line(1, 25_000), line(2, 22_500, 2000)), 100_000);
    expect(serverProblem(done.payload)).toBeNull();
  });

  test("tax, service charge and rounding, with the order-type rule that priced the cart", () => {
    const cart = withLines(
      {
        tax_rate_bp: 1100,
        service_charge_bp: 500,
        service_order_types: ["dine_in"],
        rounding_mode: "nearest",
        rounding_unit: 100,
      },
      line(1, 18_333, 1500),
    );
    const done = pay(cart, 100_000);
    expect(serverProblem(done.payload)).toBeNull();
    expect(done.payload.order.service_order_types).toEqual(["dine_in"]);
    expect(done.payload.order.tax_rate_bp).toBe(1100);
  });

  test("fractional quantities go out as exact decimals with at most three places", () => {
    for (const q of [1, 1500, 2250, 7, 1001, 333, 1234, 5000]) {
      const done = pay(withLines({}, line(1, 1_000, q)), 100_000_000);
      expect(serverProblem(done.payload)).toBeNull();
    }
  });

  test("no shift (rule switched off): the sale carries no shift id", () => {
    const done = pay(withLines({}, line(1, 5_000)), 5_000, null);
    expect(serverProblem(done.payload)).toBeNull();
    expect(done.payload.order.shift_id).toBeNull();
    expect(done.payload.payments[0]?.shift_id).toBeNull();
  });

  test("a removed line is not sent", () => {
    const cart = withLines({}, line(1, 5_000), line(2, 7_000, 1000, { status: "removed" }));
    const done = pay(cart, 5_000);
    expect(done.payload.lines).toHaveLength(1);
    expect(serverProblem(done.payload)).toBeNull();
  });

  test("the numbers are consistent: tendered minus change is the amount", () => {
    const done = pay(withLines({}, line(1, 47_500)), 100_000);
    const p = done.payload.payments[0] as unknown as { amount: number; tendered: number; change_due: number };
    expect(p.tendered - p.change_due).toBe(p.amount);
    expect(p.amount).toBe(47_500);
  });

  test("the checker itself refuses what the server refuses", () => {
    const good = pay(withLines({}, line(1, 5_000)), 5_000).payload;
    const clone = (): { order: Obj; lines: Obj[]; payments: Obj[] } => JSON.parse(JSON.stringify(good));
    const foreign = clone();
    foreign.order.device_id = "0193a6f2-0000-7000-8000-0000000000ff";
    expect(serverProblem(foreign)).toContain("device_id");
    const card = clone();
    card.payments[0].method_code = "qris";
    expect(serverProblem(card)).toBe("payment.method_code");
    const exp = clone();
    exp.lines[0].qty = 1e-7;
    expect(serverProblem(exp)).toContain("line.qty");
  });
});
