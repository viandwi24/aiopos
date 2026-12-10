import { describe, expect, test } from "bun:test";
import { checkCash, quickAmounts } from "./payment";

describe("quickAmounts", () => {
  test("Rp47.500 offers only 50.000 and 100.000 (spec CORE-16)", () => {
    expect(quickAmounts(47_500)).toEqual([50_000, 100_000]);
  });

  test("three smallest distinct round-ups", () => {
    expect(quickAmounts(27_750)).toEqual([30_000, 50_000, 100_000]);
    expect(quickAmounts(12_000)).toEqual([15_000, 20_000, 50_000]);
    expect(quickAmounts(4_000)).toEqual([5_000, 10_000, 50_000]);
  });

  test("an amount equal to the total is left to Uang pas", () => {
    expect(quickAmounts(50_000)).toEqual([100_000]);
    expect(quickAmounts(100_000)).toEqual([]);
  });

  test("at most three, all above the total, distinct and rising", () => {
    for (const total of [1, 999, 5_000, 29_000, 99_999, 100_000, 1_234_567]) {
      const q = quickAmounts(total);
      expect(q.length).toBeLessThanOrEqual(3);
      expect(q.every((a) => a > total)).toBe(true);
      expect([...q].sort((a, b) => a - b)).toEqual(q);
      expect(new Set(q).size).toBe(q.length);
    }
  });

  test("nothing for a total that cannot be paid", () => {
    expect(quickAmounts(0)).toEqual([]);
    expect(quickAmounts(-5)).toEqual([]);
    expect(quickAmounts(1.5)).toEqual([]);
  });
});

describe("checkCash", () => {
  test("Rp100.000 for Rp47.500 gives Rp52.500 change (issue #25)", () => {
    expect(checkCash(47_500, 100_000)).toEqual({
      ok: true,
      amount: 47_500,
      tendered: 100_000,
      change: 52_500,
    });
  });

  test("exact amount has no change", () => {
    expect(checkCash(47_500, 47_500)).toMatchObject({ ok: true, change: 0 });
  });

  test("less than the total cannot close the order (CORE-16)", () => {
    expect(checkCash(47_500, 47_499)).toEqual({ ok: false, reason: "short", short: 1 });
    expect(checkCash(47_500, 0)).toMatchObject({ ok: false, reason: "short" });
  });

  test("no total, no payment; absurd amounts are refused", () => {
    expect(checkCash(0, 1000)).toEqual({ ok: false, reason: "no_total" });
    expect(checkCash(1000, 1e15)).toEqual({ ok: false, reason: "too_large" });
    expect(checkCash(1000, 1000.5)).toEqual({ ok: false, reason: "too_large" });
  });
});
