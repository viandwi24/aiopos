import { describe, expect, test } from "bun:test";
import {
  checkInvoiceFile,
  type DraftLine,
  draftTotal,
  firstBadLine,
  lineSum,
  reviewBody,
  toDraft,
  unmappedCount,
} from "./invoice.js";

const limits = { max_image_bytes: 2 * 1024 * 1024, max_pdf_bytes: 5 * 1024 * 1024 };

describe("checkInvoiceFile", () => {
  test("accepts the three types and applies the limit of each", () => {
    expect(checkInvoiceFile({ type: "image/jpeg", size: 1000 }, limits)).toBeNull();
    expect(checkInvoiceFile({ type: "image/png", size: 1000 }, limits)).toBeNull();
    expect(checkInvoiceFile({ type: "application/pdf", size: 4 * 1024 * 1024 }, limits)).toBeNull();
    expect(checkInvoiceFile({ type: "image/jpeg", size: 3 * 1024 * 1024 }, limits)).toBe("tooLarge");
    expect(checkInvoiceFile({ type: "application/pdf", size: 6 * 1024 * 1024 }, limits)).toBe("tooLarge");
  });
  test("refuses anything else", () => {
    for (const type of ["image/svg+xml", "image/webp", "text/html", ""]) {
      expect(checkInvoiceFile({ type, size: 10 }, limits)).toBe("type");
    }
  });
});

const line = (over: Partial<DraftLine> = {}): DraftLine => ({
  id: "l1",
  name: "Gula",
  qty: "2,5",
  unit: "kg",
  cost: "10000",
  itemId: "",
  suggested: false,
  skip: false,
  ...over,
});

describe("review lines", () => {
  test("a line sum rounds half up like the server", () => {
    expect(lineSum(line({ qty: "2,5", cost: "10000" }))).toBe(25000);
    expect(lineSum(line({ qty: "0,001", cost: "500" }))).toBe(1);
    expect(lineSum(line({ qty: "0", cost: "500" }))).toBeNull();
    expect(lineSum(line({ qty: "1", cost: "abc" }))).toBeNull();
  });

  test("the total skips skipped and invalid lines; unmapped counts what still needs an item", () => {
    const lines = [
      line({ itemId: "v1" }),
      line({ id: "l2", skip: true }),
      line({ id: "l3", qty: "x" }),
      line({ id: "l4" }),
    ];
    expect(draftTotal(lines)).toBe(25000 + 25000);
    expect(unmappedCount(lines)).toBe(2);
  });

  test("the first bad line is 1-based", () => {
    expect(firstBadLine([line(), line({ name: " " })])).toBe(2);
    expect(firstBadLine([line()])).toBeNull();
  });

  test("the body keeps the typed values, maps a chosen item as a variant and turns empty text into null", () => {
    const body = reviewBody(
      { supplierId: "", supplierText: " CV Maju ", invoiceNo: "", invoiceDate: "2026-12-01" },
      [line({ itemId: "v1", qty: "2,5" }), line({ id: "l2", unit: "", skip: true })],
    );
    expect(body.supplier_id).toBeNull();
    expect(body.supplier_text).toBe("CV Maju");
    expect(body.invoice_no).toBeNull();
    expect(body.invoice_date).toBe("2026-12-01");
    expect(body.lines[0]).toMatchObject({
      qty: "2.5",
      unit_cost: 10000,
      kind: "variant",
      item_id: "v1",
      skip: false,
    });
    expect(body.lines[1]).toMatchObject({ unit: null, kind: null, item_id: null, skip: true });
  });

  test("toDraft shows a server quantity with a comma", () => {
    const d = toDraft({
      id: "a",
      name: "Gula",
      qty: "2.5",
      unit: null,
      unit_cost: 9000,
      kind: null,
      item_id: null,
      item_name: null,
      suggested: false,
      skip: false,
      line_total: 22500,
    });
    expect(d.qty).toBe("2,5");
    expect(d.unit).toBe("");
    expect(d.cost).toBe("9000");
  });
});
