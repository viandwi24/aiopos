import { describe, expect, test } from "bun:test";
import {
  defaultVariant,
  filterProducts,
  findByCode,
  fold,
  normalizeCatalog,
  type RawProduct,
  type RawVariant,
  startingPrice,
  UNCATEGORIZED,
} from "./catalog";
import { product } from "./fixtures";

const cats = [
  { id: "c2", name: "Minuman", sort: 2 },
  { id: "c1", name: "Makanan", sort: 1 },
  { id: "c3", name: "Lama", sort: 3, archived_at: "2026-01-01T00:00:00Z" },
];
const prods: RawProduct[] = [
  { id: "p1", name: "Nasi Goreng", category_id: "c1" },
  { id: "p2", name: "Es Teh", category_id: "c2", tax_exempt: true },
  { id: "p3", name: "Tanpa Varian", category_id: "c1" },
  { id: "p4", name: "Diarsipkan", archived_at: "2026-01-01T00:00:00Z" },
  { id: "p5", name: "Kategori Hilang", category_id: "c3" },
];
const vars: RawVariant[] = [
  { id: "v1", product_id: "p1", sku: "NG-1", barcode: "899001", price: 25000, is_default: true },
  { id: "v2", product_id: "p2", name: "Manis", sku: "ET-M", price: "5000" },
  { id: "v3", product_id: "p2", name: "Tawar", sku: "ET-T", price: 4000, sort: 1, is_default: true },
  { id: "v4", product_id: "p4", sku: "X", price: 1 },
  { id: "v5", product_id: "p5", sku: "KH", price: -5 },
];

describe("normalizeCatalog", () => {
  const c = normalizeCatalog(cats, prods, vars);

  test("categories are sorted and archived ones dropped", () => {
    expect(c.categories.map((x) => x.name)).toEqual(["Makanan", "Minuman"]);
  });

  test("products without a usable variant, or archived, are dropped", () => {
    expect(c.products.map((p) => p.name)).toEqual(["Es Teh", "Nasi Goreng"]);
  });

  test("string prices are read as rupiah", () => {
    expect(c.products[0].variants.find((v) => v.id === "v2")?.price).toBe(5000);
  });

  test("exactly one default variant", () => {
    const teh = c.products[0];
    expect(teh.variants.filter((v) => v.is_default)).toHaveLength(1);
    expect(defaultVariant(teh).id).toBe("v3");
  });

  test("without a flagged default the first variant is used", () => {
    const only = normalizeCatalog([], [{ id: "p", name: "A" }], [{ id: "v", product_id: "p", price: 1 }]);
    expect(only.products[0].variants[0].is_default).toBe(true);
  });

  test("tax flag and unknown category carry over", () => {
    expect(c.products[0].tax_exempt).toBe(true);
    expect(c.products[1].tax_exempt).toBe(false);
    expect(
      normalizeCatalog(
        cats,
        [{ id: "p", name: "A", category_id: "ghost" }],
        [{ id: "v", product_id: "p", price: 1 }],
      ).products[0].category_id,
    ).toBeNull();
  });
});

describe("filterProducts", () => {
  const nasi = product(1, "Nasi Goreng", 25_000, { category_id: "c1" });
  const teh = product(2, "Es Téh", 5_000, { category_id: "c2" });
  const all = [nasi, teh];

  test("no filter returns everything", () => {
    expect(filterProducts(all, null, "")).toHaveLength(2);
  });

  test("category", () => {
    expect(filterProducts(all, "c2", "").map((p) => p.name)).toEqual(["Es Téh"]);
  });

  test("a product without a known category shows under Tanpa kategori, and still under Semua", () => {
    const lost = product(3, "Kategori Hilang", 7_000, { category_id: null });
    const list = [...all, lost];
    expect(filterProducts(list, UNCATEGORIZED, "").map((p) => p.name)).toEqual(["Kategori Hilang"]);
    expect(filterProducts(list, null, "")).toHaveLength(3);
    expect(filterProducts(list, "c2", "").map((p) => p.name)).toEqual(["Es Téh"]);
  });

  test("name search ignores case, accents and spacing", () => {
    expect(filterProducts(all, null, "  es   TEH ")).toHaveLength(1);
  });

  test("every word must match", () => {
    expect(filterProducts(all, null, "nasi teh")).toHaveLength(0);
    expect(filterProducts(all, null, "goreng nasi")).toHaveLength(1);
  });

  test("SKU and barcode match too", () => {
    const withCode = product(3, "Roti", 9_000, {
      variants: [
        { id: "v", name: "Standar", sku: "RT-01", barcode: "8991234", price: 9_000, is_default: true },
      ],
    });
    expect(filterProducts([withCode], null, "rt-01")).toHaveLength(1);
    expect(filterProducts([withCode], null, "8991")).toHaveLength(1);
  });

  test("category and query together", () => {
    expect(filterProducts(all, "c1", "teh")).toHaveLength(0);
  });

  test("fold", () => {
    expect(fold(" Éé  Ab ")).toBe("ee ab");
  });
});

describe("findByCode", () => {
  const withCode = product(3, "Roti", 9_000, {
    variants: [
      { id: "v", name: "Standar", sku: "RT-01", barcode: "8991234", price: 9_000, is_default: true },
    ],
  });

  test("by barcode", () => {
    expect(findByCode([withCode], "8991234")?.variant.id).toBe("v");
  });

  test("by SKU, case and spaces ignored", () => {
    expect(findByCode([withCode], " rt-01 ")?.product.name).toBe("Roti");
  });

  test("unknown or empty code finds nothing", () => {
    expect(findByCode([withCode], "000")).toBeNull();
    expect(findByCode([withCode], "  ")).toBeNull();
  });

  test("a partial code does not match", () => {
    expect(findByCode([withCode], "8991")).toBeNull();
  });
});

describe("startingPrice", () => {
  test("one variant", () => {
    expect(startingPrice(product(1, "A", 5_000))).toEqual({ price: 5_000, from: false });
  });

  test("several prices show a 'from' price", () => {
    const p = product(1, "A", 5_000, {
      variants: [
        { id: "a", name: "S", sku: "a", barcode: null, price: 7_000, is_default: true },
        { id: "b", name: "L", sku: "b", barcode: null, price: 5_000, is_default: false },
      ],
    });
    expect(startingPrice(p)).toEqual({ price: 5_000, from: true });
  });

  test("several variants with the same price are not 'from'", () => {
    const p = product(1, "A", 5_000, {
      variants: [
        { id: "a", name: "S", sku: "a", barcode: null, price: 5_000, is_default: true },
        { id: "b", name: "L", sku: "b", barcode: null, price: 5_000, is_default: false },
      ],
    });
    expect(startingPrice(p).from).toBe(false);
  });
});
