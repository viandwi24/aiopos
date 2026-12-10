import { describe, expect, test } from "bun:test";
import { type BulkForm, buildPayload, bulkCodeText, resultSummary } from "./bulk.js";

const form = (over: Partial<BulkForm> = {}): BulkForm => ({
  categoryId: "",
  mode: "percent",
  value: "",
  minStock: "",
  ...over,
});

describe("buildPayload", () => {
  test("archive and restore need nothing", () => {
    expect(buildPayload("archive", form())).toEqual({ ok: true, payload: {} });
    expect(buildPayload("restore", form())).toEqual({ ok: true, payload: {} });
  });

  test("an empty category clears it, a chosen one is sent", () => {
    expect(buildPayload("set_category", form())).toEqual({ ok: true, payload: { category_id: null } });
    expect(buildPayload("set_category", form({ categoryId: "c1" }))).toEqual({
      ok: true,
      payload: { category_id: "c1" },
    });
  });

  test("a price change is a non-zero whole number, signed", () => {
    expect(buildPayload("price_adjust", form({ value: "-5" }))).toEqual({
      ok: true,
      payload: { mode: "percent", value: -5 },
    });
    expect(buildPayload("price_adjust", form({ mode: "amount", value: " 1500 " }))).toEqual({
      ok: true,
      payload: { mode: "amount", value: 1500 },
    });
    for (const bad of ["", "0", "1,5", "abc", "10%"])
      expect(buildPayload("price_adjust", form({ value: bad })).ok).toBe(false);
  });

  test("minimum stock: empty switches the warning off, decimals use a dot or a comma", () => {
    expect(buildPayload("set_min_stock", form())).toEqual({ ok: true, payload: { min_stock: null } });
    expect(buildPayload("set_min_stock", form({ minStock: "2,5" }))).toEqual({
      ok: true,
      payload: { min_stock: "2.5" },
    });
    expect(buildPayload("set_min_stock", form({ minStock: "-1" })).ok).toBe(false);
    expect(buildPayload("set_min_stock", form({ minStock: "1.2345" })).ok).toBe(false);
  });
});

describe("results", () => {
  test("summary and known codes", () => {
    expect(
      resultSummary({ action: "archive", requested: 3, changed: 1, unchanged: 1, failed: 1, items: [] }),
    ).toBe("1 berubah, 1 sudah sesuai, 1 gagal.");
    expect(bulkCodeText("invalid_price")).toContain("negatif");
    expect(bulkCodeText("zzz")).toBe("zzz");
  });
});
