import { describe, expect, test } from "bun:test";
import { problemText } from "./errors.js";
import { parseOptionalRupiah, parseRupiah } from "./price.js";
import { costLabel, hasRealVariants, type Product, priceLabel, type Variant } from "./summary.js";
import { fill } from "./text.js";

function variant(over: Partial<Variant> = {}): Variant {
  return {
    id: "v1",
    name: "Biasa",
    is_default: true,
    sku: "SKU-1",
    barcode: null,
    price: 15000,
    cost: null,
    archived: false,
    ...over,
  };
}
function product(variants: Variant[]): Product {
  return {
    id: "p1",
    name: "Kopi",
    category_id: null,
    kind: "item",
    track_stock: true,
    tax_exempt: false,
    variants,
    modifier_group_ids: [],
    archived: false,
    updated_at: "2026-12-08T00:00:00Z",
  };
}

describe("parseRupiah", () => {
  test("whole rupiah, with or without thousand dots and Rp", () => {
    expect(parseRupiah("15000")).toBe(15000);
    expect(parseRupiah("15.000")).toBe(15000);
    expect(parseRupiah(" Rp 1.250.000 ")).toBe(1250000);
    expect(parseRupiah("0")).toBe(0);
  });
  test("refuses decimals, commas, letters, negatives and wrong dots", () => {
    for (const bad of ["", "1,5", "1.5", "15.00", "abc", "-100", "1.00.000", "12 000", "1e3"])
      expect(parseRupiah(bad)).toBeNull();
  });
  test("refuses an amount beyond the safe limit", () => {
    expect(parseRupiah("9999999999999999")).toBeNull();
  });
  test("optional: empty is undefined, bad is null", () => {
    expect(parseOptionalRupiah("  ")).toBeUndefined();
    expect(parseOptionalRupiah("x")).toBeNull();
    expect(parseOptionalRupiah("500")).toBe(500);
  });
});

describe("product summary", () => {
  test("one price, a range, and archived variants are left out", () => {
    expect(priceLabel(product([variant()]))).toBe("Rp15.000");
    expect(
      priceLabel(
        product([variant({ price: 12000 }), variant({ id: "v2", is_default: false, price: 18000 })]),
      ),
    ).toBe("Rp12.000 – Rp18.000");
    expect(
      priceLabel(
        product([
          variant({ price: 12000 }),
          variant({ id: "v2", is_default: false, price: 18000, archived: true }),
        ]),
      ),
    ).toBe("Rp12.000");
  });
  test("cost is null when no variant has one", () => {
    expect(costLabel(product([variant()]))).toBeNull();
    expect(costLabel(product([variant({ cost: 9000 })]))).toBe("Rp9.000");
  });
  test("the lone default variant is not a real variant", () => {
    expect(hasRealVariants(product([variant()]))).toBe(false);
    expect(hasRealVariants(product([variant(), variant({ id: "v2", is_default: false })]))).toBe(true);
  });
});

describe("messages", () => {
  test("fill keeps unknown placeholders visible", () => {
    expect(fill("{n} varian", { n: 3 })).toBe("3 varian");
    expect(fill("{a} {b}", { a: "x" })).toBe("x {b}");
  });
  test("problems read as one Indonesian sentence", () => {
    expect(problemText({ status: 409, code: "sku_taken" })).toContain("SKU");
    expect(problemText({ status: 422, code: "last_active_variant" })).toContain("Varian aktif terakhir");
    expect(problemText({ status: 422, code: "last_active_variant" }, "restore")).toContain("dipulihkan");
    expect(problemText({ status: 0, code: "network" })).toContain("Tidak tersambung");
    expect(problemText({ status: 412, code: "" })).toContain("diubah orang lain");
    expect(problemText({ status: 401, code: "x" })).toContain("Sesi");
    expect(problemText({ status: 500, code: "" })).toContain("kesalahan");
    expect(problemText({ status: 422, code: "invalid", detail: "price" })).toContain("price");
  });
});
