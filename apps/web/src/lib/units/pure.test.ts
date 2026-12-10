import { describe, expect, test } from "bun:test";
import { parseQty, parseRp, qtyText } from "./pure.js";

describe("units form helpers", () => {
  test("quantities in thousandths", () => {
    expect(parseQty("12")).toBe(12_000);
    expect(parseQty("0,5")).toBe(500);
    expect(parseQty("0.001")).toBe(1);
    expect(parseQty("0")).toBeNull();
    expect(parseQty("1,2345")).toBeNull();
    expect(parseQty("100001")).toBeNull();
    expect(qtyText(12_000)).toBe("12");
    expect(qtyText(500)).toBe("0,5");
    expect(qtyText(1_250)).toBe("1,25");
  });
  test("rupiah", () => {
    expect(parseRp("12.500")).toBe(12_500);
    expect(parseRp("Rp 9000")).toBe(9_000);
    expect(parseRp("12,5")).toBeNull();
    expect(parseRp("")).toBeNull();
  });
});
