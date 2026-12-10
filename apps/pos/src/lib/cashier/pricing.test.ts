import { describe, expect, test } from "bun:test";
import { addItem, type Deps, totals } from "./cart";
import { emptyCart, NO_TAX, product } from "./fixtures";
import {
  chargeFields,
  chargeRows,
  copyPricing,
  readCharges,
  readChargesChecked,
  readPricing,
} from "./pricing";
import type { Pricing } from "./types";

const deps: Deps = {
  id: () => "0193a6f2-2000-7000-8000-000000000001",
  now: () => new Date("2026-12-06T03:00:00.000Z"),
};

// Two taxes (10% and 5%, neutral example numbers) and a Rp1.000 packaging fee.
const TWO: Pricing = {
  ...NO_TAX,
  tax_rate_bp: 1000,
  taxes: [
    { name: "PPN", rate_bp: 1000 },
    { name: "Pajak daerah", rate_bp: 500 },
  ],
  fees: [{ name: "Kemasan", kind: "amount", value: 1000, taxable: false, order_types: [] }],
};

const nasi = product(1, "Nasi", 50_000);

describe("several taxes and fees on the cart", () => {
  test("a business with one tax and no fee is untouched", () => {
    const cart = addItem(emptyCart({ ...NO_TAX, tax_rate_bp: 1100 }), nasi, nasi.variants[0], deps);
    const t = totals(cart);
    expect(t.tax_total).toBe(5500);
    expect(t.tax_lines).toBeUndefined();
    expect(t.fee_lines).toBeUndefined();
    expect(chargeRows(cart.pricing, cart.order_type, t)).toEqual({});
  });

  test("two taxes and a fee total like the server: 50.000 + 7.500 + 1.000", () => {
    const cart = addItem(emptyCart(TWO), nasi, nasi.variants[0], deps);
    const t = totals(cart);
    expect(t.tax_lines).toEqual([5000, 2500]);
    expect(t.fee_lines).toEqual([1000]);
    expect(t.tax_total).toBe(7500);
    expect(t.total).toBe(58_500);
  });

  test("receipt rows are named, one per tax and fee; the percent can be hidden", () => {
    const cart = addItem(emptyCart(TWO), nasi, nasi.variants[0], deps);
    const t = totals(cart);
    expect(chargeRows(cart.pricing, cart.order_type, t)).toEqual({
      taxes: [
        { label: "PPN (10%)", amount: 5000 },
        { label: "Pajak daerah (5%)", amount: 2500 },
      ],
      fees: [{ label: "Kemasan", amount: 1000 }],
    });
    expect(chargeRows(cart.pricing, cart.order_type, t, true).taxes?.[0]?.label).toBe("PPN");
  });

  test("a fee for delivery only does not apply to dine-in", () => {
    const p: Pricing = {
      ...TWO,
      fees: [{ name: "Antar", kind: "amount", value: 3000, taxable: false, order_types: ["delivery"] }],
    };
    const dineIn = totals(addItem(emptyCart(p), nasi, nasi.variants[0], deps));
    expect(dineIn.fee_lines).toBeUndefined();
    expect(dineIn.total).toBe(57_500);
  });

  test("the copy on a bill is independent of the settings object", () => {
    const copy = copyPricing(TWO);
    expect(copy).toEqual(TWO);
    copy.taxes?.push({ name: "X", rate_bp: 1 });
    expect(TWO.taxes).toHaveLength(2);
    expect(chargeFields(NO_TAX)).toEqual({});
  });
});

describe("the pricing a QR pay-now total was quoted with (PAR-11 coupling)", () => {
  test("is read whole from the server's copy and prices the bill the same, whatever the settings are now", () => {
    const quoted = readPricing({
      tax_rate_bp: 1000,
      tax_inclusive: false,
      tax_includes_service: false,
      service_charge_bp: 0,
      service_order_types: [],
      rounding_mode: "none",
      rounding_unit: 1,
      taxes: [
        { name: "PPN", rate_bp: 1000, compound: false },
        { name: "Pajak daerah", rate_bp: 500, compound: false },
      ],
      fees: [{ name: "Kemasan", kind: "amount", value: 1000, taxable: false, order_types: [] }],
    });
    expect(quoted).not.toBeNull();
    // The settings of the till now: tax raised to 20%, no extra tax, no fee.
    const now: Pricing = { ...NO_TAX, tax_rate_bp: 2000 };
    const withNow = totals(addItem(emptyCart(now), nasi, nasi.variants[0], deps)).total;
    const withQuote = totals(addItem(emptyCart(quoted as Pricing), nasi, nasi.variants[0], deps)).total;
    expect(withNow).toBe(60_000);
    expect(withQuote).toBe(58_500);
  });

  test("a broken block is not read", () => {
    expect(readPricing({ tax_rate_bp: "x" })).toBeNull();
    expect(readPricing(null)).toBeNull();
  });
});

describe("readCharges with unreadable entries", () => {
  const good = { name: "PB1", rate_bp: 1000 };
  test("counts what it dropped, keeps the readable entries", () => {
    const r = readChargesChecked({
      taxes: [good, { name: "", rate_bp: 5 }],
      fees: [{ name: "X", kind: "bad", value: 1 }],
    });
    expect(r.dropped).toBe(2);
    expect(r.charges.taxes).toEqual([good]);
    expect(r.charges.fees).toBeUndefined();
    expect(readChargesChecked({ taxes: [good] }).dropped).toBe(0);
  });

  test("readCharges drops what does not read; readChargesChecked reports it", () => {
    expect(readCharges({ taxes: [{ rate_bp: 5 }] })).toEqual({});
    expect(readChargesChecked({ taxes: [{ rate_bp: 5 }] }).dropped).toBe(1);
  });
});

describe("a fee for flagged products only (PAR-16)", () => {
  const FLAG: Pricing = {
    ...NO_TAX,
    fees: [{ name: "Kemasan", kind: "amount", value: 1000, applies_to: "product_flag", order_types: [] }],
  };
  const box = product(2, "Es Krim", 8_000, { fee_flag: true });

  test("a plain product is not charged; a flagged one is, once per order", () => {
    const plain = addItem(emptyCart(FLAG), nasi, nasi.variants[0], deps);
    expect(totals(plain).fee_lines).toEqual([0]);
    expect(totals(plain).total).toBe(50_000);
    let cart = addItem(emptyCart(FLAG), nasi, nasi.variants[0], deps);
    cart = addItem(cart, box, box.variants[0], { ...deps, id: () => "0193a6f2-2000-7000-8000-000000000002" });
    expect(cart.lines[1].fee_flag).toBe(true);
    expect(cart.lines[0].fee_flag).toBeUndefined();
    expect(totals(cart).fee_lines).toEqual([1000]);
    expect(totals(cart).total).toBe(59_000);
  });

  test("the flag survives the stored copy of an order's fees", () => {
    expect(readCharges({ fees: FLAG.fees }).fees?.[0].applies_to).toBe("product_flag");
  });
});
