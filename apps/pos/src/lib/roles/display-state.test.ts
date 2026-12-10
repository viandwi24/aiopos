import { describe, expect, test } from "bun:test";
import type { Cart } from "../cashier/types";
import {
  buildDisplayState,
  FOLLOW_MS,
  MAX_LINES,
  readFrom,
  readState,
  received,
  STALE_MS,
  START,
  sameState,
  THANKS_MS,
  tick,
} from "./display-state";

const line = (i: number, price = 10_000, qty = 1000) => ({
  id: `l${i}`,
  product_id: `p${i}`,
  variant_id: `v${i}`,
  product_name: `Menu ${i}`,
  variant_name: i === 0 ? "Besar" : "",
  category_id: null,
  qty_milli: qty,
  unit_price: price,
  tax_exempt: false,
  note: "",
  status: "active" as const,
  created_at: "2026-12-08T10:00:00Z",
});

function cart(n: number, extra: Partial<Cart["pricing"]> = {}): Cart {
  return {
    id: "c1",
    number: "KMG-K1-261208-0001",
    identity: { business_id: "b", outlet_id: "o", device_id: "d", outlet_code: "KMG", device_code: "K1" },
    created_by: "m1",
    created_at: "2026-12-08T10:00:00Z",
    order_type: "dine_in",
    pricing: {
      tax_rate_bp: 1100,
      tax_inclusive: false,
      tax_includes_service: false,
      service_charge_bp: 0,
      service_order_types: [],
      rounding_mode: "none",
      rounding_unit: 1,
      ...extra,
    },
    lines: Array.from({ length: n }, (_, i) => line(i)),
  } as unknown as Cart;
}

describe("buildDisplayState", () => {
  test("no cart or no active line is the welcome screen", () => {
    expect(buildDisplayState(null).phase).toBe("idle");
    expect(buildDisplayState(cart(0)).phase).toBe("idle");
  });

  test("the numbers are the till's: the display adds nothing", () => {
    const s = buildDisplayState(cart(2));
    expect(s.phase).toBe("cart");
    expect(s.subtotal).toBe(20_000);
    expect(s.total).toBe(22_200); // 11% tax from computeOrder
    // extra closes the sum for the screen: subtotal - discount + extra = total.
    expect((s.subtotal ?? 0) - (s.discount ?? 0) + (s.extra ?? 0)).toBe(s.total ?? -1);
    expect(s.lines?.[0]).toEqual({ name: "Menu 0 · Besar", qty: "1", total: 10_000 });
  });

  test("more than 15 lines: the rest is counted", () => {
    const s = buildDisplayState(cart(MAX_LINES + 3));
    expect(s.lines?.length).toBe(MAX_LINES);
    expect(s.more).toBe(3);
  });

  test("the QR is sent only while it is shown and fits", () => {
    expect(buildDisplayState(cart(1), { qris: "0002" }).phase).toBe("qris");
    expect(buildDisplayState(cart(1), { qris: "0002" }).qris).toBe("0002");
    expect(buildDisplayState(cart(1), { qris: "x".repeat(2000) }).phase).toBe("cart");
    expect(buildDisplayState(cart(1)).qris).toBeNull();
  });

  test("paid is thanks with the change, never negative", () => {
    expect(buildDisplayState(cart(1), { paid: { change: 5000 } })).toEqual({ phase: "thanks", change: 5000 });
    expect(buildDisplayState(null, { paid: { change: -1 } }).change).toBe(0);
  });

  test("same state is not published twice", () => {
    const a = buildDisplayState(cart(1));
    expect(sameState(a, buildDisplayState(cart(1)))).toBe(true);
    expect(sameState(a, buildDisplayState(cart(2)))).toBe(false);
    expect(sameState(null, a)).toBe(false);
  });
});

describe("readState", () => {
  test("a good event", () => {
    const s = readState({ phase: "cart", lines: [{ name: "Kopi", qty: "2", total: 30_000 }], total: 30_000 });
    expect(s?.lines).toEqual([{ name: "Kopi", qty: "2", total: 30_000 }]);
    expect(s?.total).toBe(30_000);
  });
  test("junk never blanks the screen", () => {
    expect(readState(null)).toBeNull();
    expect(readState({ phase: "party" })).toBeNull();
    expect(readState({ phase: "cart", lines: [{ name: 1 }, null, "x"], total: 1.5 })?.lines).toEqual([]);
    expect(readState({ phase: "cart", total: 1.5 })?.total).toBe(0);
  });
});

describe("view over time", () => {
  test("thanks ends after 8 seconds, a cart stays", () => {
    const thanks = received(START, { phase: "thanks", change: 1000 }, 1000);
    expect(tick(thanks, 1000 + THANKS_MS - 1).state.phase).toBe("thanks");
    expect(tick(thanks, 1000 + THANKS_MS).state.phase).toBe("idle");
    const cartView = received(START, { phase: "cart", total: 1 }, 1000);
    expect(tick(cartView, 1000 + THANKS_MS * 2).state.phase).toBe("cart");
    expect(tick(cartView, 1000 + STALE_MS).state.phase).toBe("idle");
  });

  test("two tills: the display stays with the first until it is idle or quiet (review p4)", () => {
    const a = received(START, { phase: "cart", total: 1 }, 1000, "till-a");
    const b = received(a, { phase: "cart", total: 2 }, 2000, "till-b");
    expect(b).toBe(a); // B is ignored while A is showing a cart
    expect(received(a, { phase: "cart", total: 3 }, 3000, "till-a").state.total).toBe(3);
    expect(received(a, { phase: "cart", total: 2 }, 1000 + FOLLOW_MS, "till-b").from).toBe("till-b"); // A went quiet
    const idleA = received(a, { phase: "idle" }, 4000, "till-a");
    expect(received(idleA, { phase: "cart", total: 2 }, 4100, "till-b").from).toBe("till-b");
    expect(readFrom({ cashier_device_id: "till-a" })).toBe("till-a");
    expect(readFrom({})).toBeNull();
  });
});
