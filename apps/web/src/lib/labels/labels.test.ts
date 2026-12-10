import { describe, expect, test } from "bun:test";
import type { Product } from "../catalog/summary.js";
import {
  codeValue,
  entriesOf,
  entryTitle,
  expand,
  hasOwnBarcode,
  type LabelEntry,
  MAX_LABELS,
  pages,
  paperOf,
  parseCopies,
  perPage,
  pngName,
} from "./labels.js";

const entry = (over: Partial<LabelEntry> = {}): LabelEntry => ({
  variantId: "v1",
  productId: "p1",
  productName: "Kopi",
  variantName: "Biasa",
  isDefault: true,
  price: 18000,
  sku: "KOPI-1",
  barcode: "5901234123457",
  copies: 1,
  ...over,
});

const product: Product = {
  id: "p1",
  name: "Kaos",
  category_id: null,
  kind: "item",
  track_stock: true,
  tax_exempt: false,
  modifier_group_ids: [],
  archived: false,
  variants: [
    {
      id: "a",
      name: "Merah / S",
      is_default: false,
      sku: "K-1",
      barcode: null,
      price: 50000,
      cost: null,
      archived: false,
    },
    {
      id: "b",
      name: "Merah / M",
      is_default: false,
      sku: "K-2",
      barcode: "96385074",
      price: 50000,
      cost: null,
      archived: true,
    },
  ],
} as unknown as Product;

describe("templates", () => {
  test("A4 3x8 has 24 labels a page; rolls have one", () => {
    expect(perPage(paperOf("a4_3x8"))).toBe(24);
    expect(perPage(paperOf("roll58"))).toBe(1);
    expect(perPage(paperOf("label33x15"))).toBe(1);
    expect(paperOf("label33x15").labelWidthMm).toBe(33);
    expect(paperOf("label33x15").labelHeightMm).toBe(15);
    expect(paperOf("roll58").labelWidthMm).toBe(58);
  });

  test("pages split a run into sheets of 24", () => {
    const labels = expand([entry({ copies: 50 })], "auto").labels;
    const sheets = pages(labels, paperOf("a4_3x8"));
    expect(sheets.map((s) => s.length)).toEqual([24, 24, 2]);
  });
});

describe("entries and values", () => {
  test("only active variants of a product become entries; a default variant is titled by the product alone", () => {
    const entries = entriesOf(product);
    expect(entries).toHaveLength(1);
    expect(entryTitle(entries[0])).toBe("Kaos Merah / S");
    expect(entryTitle(entry())).toBe("Kopi");
  });

  test("the bars carry the barcode, else the SKU; no barcode means the internal-barcode button applies", () => {
    expect(codeValue(entry())).toBe("5901234123457");
    expect(codeValue(entry({ barcode: "  " }))).toBe("KOPI-1");
    expect(hasOwnBarcode(entry({ barcode: null }))).toBe(false);
    expect(hasOwnBarcode(entry())).toBe(true);
  });

  test("copies: whole numbers from 1, capped", () => {
    expect(parseCopies("3")).toBe(3);
    expect(parseCopies("0")).toBe(1);
    expect(parseCopies("-2")).toBe(1);
    expect(parseCopies("2.5")).toBe(1);
    expect(parseCopies("abc")).toBe(1);
    expect(parseCopies("999999")).toBe(MAX_LABELS);
  });
});

describe("expand", () => {
  test("copies repeat in order with unique keys; auto format follows the value", () => {
    const { labels, capped } = expand(
      [entry({ copies: 2 }), entry({ variantId: "v2", barcode: "SKU-9", copies: 1 })],
      "auto",
    );
    expect(capped).toBe(false);
    expect(labels.map((l) => l.key)).toEqual(["v1:0", "v1:1", "v2:0"]);
    expect(labels.map((l) => l.format)).toEqual(["ean13", "ean13", "code128"]);
    expect(labels.every((l) => l.problem === null)).toBe(true);
  });

  test("a forced format the value does not fit shows its problem instead of failing the run", () => {
    const { labels } = expand([entry({ barcode: "123456" })], "ean13");
    expect(labels[0].problem).toBe("bad_length");
    const wrongCheck = expand([entry({ barcode: "5901234123458" })], "ean13").labels[0];
    expect(wrongCheck.problem).toBe("bad_check");
  });

  test("an entry with neither barcode nor SKU has an empty value problem", () => {
    const { labels } = expand([entry({ barcode: null, sku: "" })], "auto");
    expect(labels[0].problem).toBe("empty");
  });

  test("a run longer than MAX_LABELS is cut and flagged", () => {
    const r = expand([entry({ copies: MAX_LABELS }), entry({ variantId: "v2", copies: 5 })], "auto");
    expect(r.labels).toHaveLength(MAX_LABELS);
    expect(r.capped).toBe(true);
  });
});

describe("pngName", () => {
  test("is safe for a file system", () => {
    expect(pngName(entry({ productName: "Kopi Susu / Es", isDefault: true }), "5901234123457")).toBe(
      "barcode-kopi-susu-es-5901234123457.png",
    );
    expect(pngName(entry({ productName: "!!!" }), "A B")).toBe("barcode-produk-AB.png");
  });
});
