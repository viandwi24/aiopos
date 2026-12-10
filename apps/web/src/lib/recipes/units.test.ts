import { describe, expect, test } from "bun:test";
import { bpText, fromCostPerK, hppOf, marginBp, parseSigned, parseWhole, toCostPerK } from "./units.js";

describe("whole numbers", () => {
  test("parseWhole takes digits only", () => {
    expect(parseWhole("1500")).toBe(1500);
    expect(parseWhole(" 0 ")).toBe(0);
    for (const bad of ["", "1,5", "1.5", "-3", "abc", "1e3", "99999999999999"])
      expect(parseWhole(bad)).toBeNull();
  });
  test("parseSigned allows a minus but not zero or fractions", () => {
    expect(parseSigned("-20")).toBe(-20);
    expect(parseSigned("20")).toBe(20);
    expect(parseSigned("-0")).toBeNull();
    expect(parseSigned("-1,5")).toBeNull();
  });
});

describe("price per unit", () => {
  test("g and ml are per 1000, pcs is per piece", () => {
    expect(toCostPerK("g", 120000)).toBe(120000);
    expect(toCostPerK("pcs", 2000)).toBe(2_000_000);
    expect(fromCostPerK("pcs", 2_000_000)).toBe(2000);
    expect(fromCostPerK("pcs", 1500)).toBeNull();
    expect(fromCostPerK("ml", 20000)).toBe(20000);
  });
});

describe("hpp", () => {
  // Same example as the server test: 18 g at 120000 + 100 ml at 20000 = 4160.
  test("sums first and rounds half up once", () => {
    expect(
      hppOf([
        { qty: 18, cost_per_k: 120000 },
        { qty: 100, cost_per_k: 20000 },
      ]),
    ).toBe(4160);
    expect(hppOf([{ qty: 1, cost_per_k: 500 }])).toBe(1); // 0.5 rounds up
    expect(hppOf([{ qty: 1, cost_per_k: 499 }])).toBe(0);
    expect(
      hppOf([
        { qty: 1, cost_per_k: 400 },
        { qty: 1, cost_per_k: 400 },
      ]),
    ).toBe(1); // 0.8, not 0 + 0
    expect(hppOf([])).toBe(0);
  });
  test("big numbers do not lose precision", () => {
    expect(hppOf([{ qty: 1_000_000_000, cost_per_k: 1_000_000_000 }])).toBe(1_000_000_000_000_000);
  });
  test("margin in basis points rounds down", () => {
    expect(marginBp(15000, 4160)).toBe(7226);
    expect(marginBp(1000, 1500)).toBe(-5000);
    expect(marginBp(0, 10)).toBeNull();
    expect(bpText(7226)).toBe("72,26%");
    expect(bpText(-5000)).toBe("-50,00%");
    expect(bpText(null)).toBe("—");
  });
});
