import { describe, expect, test } from "bun:test";
import { expand, type LabelEntry, paperOf } from "./labels.js";
import { labelCss, labelsHtml, printDocument } from "./print-html.js";

const entry = (over: Partial<LabelEntry> = {}): LabelEntry => ({
  variantId: "v1",
  productId: "p1",
  productName: "Kopi <Susu>",
  variantName: "Biasa",
  isDefault: true,
  price: 18000,
  sku: "KOPI-1",
  barcode: "5901234123457",
  copies: 1,
  ...over,
});
const all = { name: true, price: true, barcode: true };

describe("label markup", () => {
  test("a cell has the escaped name, the barcode drawing and the price", () => {
    const { labels } = expand([entry()], "auto");
    const html = labelsHtml(labels, paperOf("roll58"), all);
    expect(html).toContain("Kopi &lt;Susu&gt;");
    expect(html).toContain("<svg");
    expect(html).toContain("Rp");
    expect(html.match(/lb-page"/g)).toHaveLength(1);
  });

  test("fields can be left out", () => {
    const { labels } = expand([entry()], "auto");
    const html = labelsHtml(labels, paperOf("roll58"), { name: false, price: false, barcode: true });
    expect(html).not.toContain("lb-name");
    expect(html).not.toContain("lb-price");
    expect(html).toContain("<svg");
  });

  test("A4 makes one page of 24 cells per 24 labels", () => {
    const { labels } = expand([entry({ copies: 30 })], "auto");
    const html = labelsHtml(labels, paperOf("a4_3x8"), all);
    expect(html.match(/class="lb-page"/g)).toHaveLength(2);
    expect(html.match(/class="lb-cell"/g)).toHaveLength(30);
  });

  test("a value that cannot be drawn shows as text in a marked box, not as bars", () => {
    const { labels } = expand([entry({ barcode: "123" })], "ean13");
    const html = labelsHtml(labels, paperOf("roll58"), all);
    expect(html).toContain("lb-problem");
    expect(html).not.toContain("<svg");
  });

  test("the document sets the page size and the template's box sizes", () => {
    const { labels } = expand([entry()], "auto");
    const doc = printDocument(labels, paperOf("label33x15"), all, "Label");
    expect(doc).toContain("@page{size:33mm 15mm;margin:0}");
    expect(labelCss(paperOf("a4_3x8"))).toContain("repeat(3,70mm)");
    expect(labelCss(paperOf("a4_3x8"))).toContain("37.125mm");
    expect(printDocument(labels, paperOf("a4_3x8"), all, "Label")).toContain("size:A4");
  });
});
