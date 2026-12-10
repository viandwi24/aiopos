import { describe, expect, test } from "bun:test";
import {
  activeLines,
  addItem,
  clearLines,
  type Deps,
  formatQty,
  lineCount,
  lineTotal,
  parseQty,
  qtyOfProduct,
  removeLine,
  setNote,
  setOrderType,
  setQty,
  totals,
} from "./cart";
import { emptyCart, NO_TAX, product } from "./fixtures";
import type { CartDiscount } from "./types";

let seq = 0;
const deps: Deps = {
  id: () => `0193a6f2-2000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date("2026-12-06T03:00:00.000Z"),
};

const nasi = product(1, "Nasi Goreng", 25_000);
const teh = product(2, "Es Teh", 5_000);

describe("addItem", () => {
  test("one tap makes one line of 1", () => {
    const cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    expect(activeLines(cart)).toHaveLength(1);
    expect(cart.lines[0]).toMatchObject({ qty_milli: 1000, unit_price: 25_000, product_name: "Nasi Goreng" });
  });

  test("tapping the same variant again adds to the same line", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    cart = addItem(cart, nasi, nasi.variants[0], deps);
    expect(activeLines(cart)).toHaveLength(1);
    expect(cart.lines[0].qty_milli).toBe(2000);
  });

  test("another product is another line", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    cart = addItem(cart, teh, teh.variants[0], deps);
    expect(lineCount(cart)).toBe(2);
  });

  test("variant name shows only when a product has several variants", () => {
    const multi = product(3, "Kopi", 20_000, {
      variants: [
        { id: "v-a", name: "Panas", sku: "K-A", barcode: null, price: 20_000, is_default: true },
        { id: "v-b", name: "Dingin", sku: "K-B", barcode: null, price: 22_000, is_default: false },
      ],
    });
    const cart = addItem(emptyCart(), multi, multi.variants[1], deps);
    expect(cart.lines[0]).toMatchObject({ variant_name: "Dingin", unit_price: 22_000 });
    expect(addItem(emptyCart(), nasi, nasi.variants[0], deps).lines[0].variant_name).toBe("");
  });

  test("it does not change the cart it was given", () => {
    const before = emptyCart();
    addItem(before, nasi, nasi.variants[0], deps);
    expect(before.lines).toHaveLength(0);
  });

  test("a tap after a removal makes a fresh line", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    cart = removeLine(cart, cart.lines[0].id);
    cart = addItem(cart, nasi, nasi.variants[0], deps);
    expect(activeLines(cart)).toHaveLength(1);
    expect(cart.lines).toHaveLength(2);
  });
});

describe("quantity", () => {
  test("setQty changes the line", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    cart = setQty(cart, cart.lines[0].id, 2500);
    expect(cart.lines[0].qty_milli).toBe(2500);
  });

  test("zero or less removes the line", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    cart = setQty(cart, cart.lines[0].id, 0);
    expect(cart.lines[0].status).toBe("removed");
    expect(lineCount(cart)).toBe(0);
  });

  test("a value above the limit is refused", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    cart = setQty(cart, cart.lines[0].id, 99_999_999);
    expect(cart.lines[0].qty_milli).toBe(1000);
  });

  test("qtyOfProduct sums the active lines of one product", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps, 1500);
    cart = addItem(cart, teh, teh.variants[0], deps);
    expect(qtyOfProduct(cart, nasi.id)).toBe(1500);
    expect(qtyOfProduct(null, nasi.id)).toBe(0);
  });
});

describe("other edits", () => {
  test("note is kept and trimmed to its limit", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    cart = setNote(cart, cart.lines[0].id, "x".repeat(300));
    expect(cart.lines[0].note).toHaveLength(200);
  });

  test("clearLines marks every line removed", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    cart = addItem(cart, teh, teh.variants[0], deps);
    cart = clearLines(cart);
    expect(lineCount(cart)).toBe(0);
    expect(cart.lines).toHaveLength(2);
  });

  test("order type can be set", () => {
    expect(setOrderType(emptyCart(), "takeaway").order_type).toBe("takeaway");
  });
});

describe("totals", () => {
  test("the sum of price times quantity when there are no rules", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps, 2000);
    cart = addItem(cart, teh, teh.variants[0], deps);
    expect(totals(cart).total).toBe(55_000);
    expect(lineTotal(cart.lines[0])).toBe(50_000);
  });

  test("removed lines do not count", () => {
    let cart = addItem(emptyCart(), nasi, nasi.variants[0], deps);
    cart = removeLine(cart, cart.lines[0].id);
    expect(totals(cart).total).toBe(0);
  });

  test("service charge follows the order type", () => {
    const pricing = { ...NO_TAX, service_charge_bp: 1000, service_order_types: ["dine_in" as const] };
    let cart = addItem(emptyCart(pricing), nasi, nasi.variants[0], deps);
    expect(totals(cart).service_charge_total).toBe(2_500);
    cart = setOrderType(cart, "takeaway");
    expect(totals(cart).service_charge_total).toBe(0);
    cart = setOrderType(cart, null);
    expect(totals(cart).service_charge_total).toBe(0);
  });

  test("exclusive tax is added on top", () => {
    const pricing = { ...NO_TAX, tax_rate_bp: 1100 };
    const cart = addItem(emptyCart(pricing), nasi, nasi.variants[0], deps);
    expect(totals(cart).tax_total).toBe(2_750);
    expect(totals(cart).total).toBe(27_750);
  });

  test("a tax-exempt product pays no tax", () => {
    const pricing = { ...NO_TAX, tax_rate_bp: 1100 };
    const free = product(4, "Air Mineral", 4_000, { tax_exempt: true });
    const cart = addItem(emptyCart(pricing), free, free.variants[0], deps);
    expect(totals(cart).tax_total).toBe(0);
  });
});

describe("quantity text", () => {
  test("format", () => {
    expect(formatQty(1000)).toBe("1");
    expect(formatQty(1250)).toBe("1,25");
    expect(formatQty(500)).toBe("0,5");
    expect(formatQty(1005)).toBe("1,005");
  });

  test("parse accepts comma and dot", () => {
    expect(parseQty("2")).toBe(2000);
    expect(parseQty("1,25")).toBe(1250);
    expect(parseQty("1.5")).toBe(1500);
    expect(parseQty(" 0,005 ")).toBe(5);
  });

  test("parse refuses nonsense", () => {
    for (const bad of ["", "0", "0,000", "-1", "abc", "1,2345", "12345", "1,", ",5"]) {
      expect(parseQty(bad)).toBeNull();
    }
  });
});

describe("reward line never merges (loyalty)", () => {
  const free = { kind: "percent", value: 10000, reason: "modul:hadiah:r1" } as unknown as CartDiscount;
  const shape = (cart: ReturnType<typeof emptyCart>) =>
    activeLines(cart)
      .map((l) => ({ qty: l.qty_milli, free: l.discount?.value === 10000 }))
      .sort((a, b) => Number(a.free) - Number(b.free));

  test("2x Kopi then a separate reward gives a paid line of 2 and a free line of 1", () => {
    let cart = addItem(emptyCart(), teh, teh.variants[0], deps, 2000);
    cart = addItem(cart, teh, teh.variants[0], deps, 1000, [], undefined, true);
    const reward = activeLines(cart).find((l) => l.qty_milli === 1000);
    expect(reward).toBeDefined();
    cart = { ...cart, lines: cart.lines.map((l) => (l.id === reward?.id ? { ...l, discount: free } : l)) };
    expect(shape(cart)).toEqual([
      { qty: 2000, free: false },
      { qty: 1000, free: true },
    ]);
  });

  test("a reward first, then 2x Kopi, keeps the free line at 1", () => {
    let cart = addItem(emptyCart(), teh, teh.variants[0], deps, 1000, [], undefined, true);
    cart = { ...cart, lines: cart.lines.map((l) => ({ ...l, discount: free })) };
    cart = addItem(cart, teh, teh.variants[0], deps, 2000);
    expect(shape(cart)).toEqual([
      { qty: 2000, free: false },
      { qty: 1000, free: true },
    ]);
    cart = addItem(cart, teh, teh.variants[0], deps);
    expect(shape(cart)).toEqual([
      { qty: 3000, free: false },
      { qty: 1000, free: true },
    ]);
  });
});
