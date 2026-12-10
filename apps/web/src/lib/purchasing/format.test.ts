import { describe, expect, test } from "bun:test";
import {
  lineTotal,
  milliText,
  orderActions,
  parseQuantity,
  parseRupiah,
  previewTotal,
  remainingMilli,
  toRequestLines,
} from "./format.js";

describe("purchasing money and quantities", () => {
  test("a line total rounds half up like the server", () => {
    // The same cases as apps/api/internal/modules/purchasing/qty_test.go.
    expect(lineTotal(12500, 2000)).toBe(25000);
    expect(lineTotal(3333, 1500)).toBe(5000); // 4999.5
    expect(lineTotal(1, 1)).toBe(0);
    expect(lineTotal(1, 500)).toBe(1);
    // Past 2^53 a plain number would lose digits.
    expect(lineTotal(999_999_999, 1_000_000_000)).toBe(999_999_999_000_000);
  });

  test("rupiah are whole numbers, dots only group", () => {
    expect(parseRupiah("12.500")).toBe(12500);
    expect(parseRupiah(" 0 ")).toBe(0);
    expect(parseRupiah("")).toBeNull();
    expect(parseRupiah("12,5")).toBeNull();
    expect(parseRupiah("-1")).toBeNull();
    expect(parseRupiah("1000000001")).toBeNull();
  });

  test("quantities: decimals for goods, whole units for ingredients", () => {
    expect(parseQuantity("2,5", "variant")).toBe(2500);
    expect(parseQuantity("0", "variant")).toBeNull();
    expect(parseQuantity("1.2345", "variant")).toBeNull();
    expect(parseQuantity("2,5", "ingredient")).toBeNull();
    expect(parseQuantity("1000", "ingredient")).toBe(1_000_000);
    expect(milliText(2500)).toBe("2.5");
    expect(milliText(3000)).toBe("3");
    expect(milliText(1)).toBe("0.001");
  });

  test("the preview needs a valid quantity and cost", () => {
    expect(previewTotal("4,5", "8.333", "variant")).toBe(37499);
    expect(previewTotal("4,5", "", "variant")).toBe(0);
    expect(previewTotal("x", "100", "variant")).toBeNull();
    expect(previewTotal("1", "1,5", "variant")).toBeNull();
  });

  test("request lines keep ids, send decimal text and add up", () => {
    const ok = toRequestLines([
      { id: "a", kind: "variant", item_id: "v1", name: "Kopi", unit: "", qty: "10", cost: "5.000" },
      { kind: "variant", item_id: "v2", name: "Teh", unit: "", qty: "4,5", cost: "8.333" },
    ]);
    expect(ok).toEqual({
      ok: true,
      total: 50000 + 37499,
      lines: [
        { id: "a", kind: "variant", item_id: "v1", qty: "10", unit_cost: 5000 },
        { kind: "variant", item_id: "v2", qty: "4.5", unit_cost: 8333 },
      ],
    });
    expect(
      toRequestLines([{ kind: "variant", item_id: "v", name: "x", unit: "", qty: "0", cost: "1" }]),
    ).toEqual({
      ok: false,
      reason: "qty",
      index: 0,
    });
    expect(
      toRequestLines([{ kind: "variant", item_id: "v", name: "x", unit: "", qty: "1", cost: "a" }]),
    ).toEqual({
      ok: false,
      reason: "cost",
      index: 0,
    });
  });

  test("what an order allows follows its status", () => {
    expect(orderActions("draft")).toEqual({
      edit: true,
      place: true,
      receive: false,
      cancel: true,
      close: false,
    });
    expect(orderActions("ordered")).toEqual({
      edit: false,
      place: false,
      receive: true,
      cancel: true,
      close: false,
    });
    expect(orderActions("partial")).toEqual({
      edit: false,
      place: false,
      receive: true,
      cancel: false,
      close: true,
    });
    expect(orderActions("received").close).toBe(true);
    expect(orderActions("closed")).toEqual({
      edit: false,
      place: false,
      receive: false,
      cancel: false,
      close: false,
    });
    expect(orderActions("cancelled").receive).toBe(false);
  });

  test("what is still to come on a line", () => {
    expect(remainingMilli("10", "6")).toBe(4000);
    expect(remainingMilli("4.5", "2.5")).toBe(2000);
    expect(remainingMilli("1", "3")).toBe(0);
  });
});
