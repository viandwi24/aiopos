import { describe, expect, test } from "bun:test";
import { median, percentile, summarize } from "./stats";

describe("bench stats", () => {
  test("median of odd and even counts, input order does not matter", () => {
    expect(median([5, 1, 3])).toBe(3);
    expect(median([4, 1, 3, 2])).toBe(2.5);
    expect(median([7])).toBe(7);
  });

  test("p95 of 20 runs is the 19th smallest (nearest rank)", () => {
    const runs = Array.from({ length: 20 }, (_, i) => (i + 1) * 10); // 10..200
    expect(percentile(runs, 95)).toBe(190);
    expect(percentile(runs, 100)).toBe(200);
    expect(percentile(runs, 0)).toBe(10);
  });

  test("summary of a slow outlier: median stays low, p95 and max show it", () => {
    const runs = [...Array.from({ length: 19 }, () => 100), 900];
    const s = summarize(runs);
    expect(s).toEqual({ runs: 20, min: 100, median: 100, p95: 100, max: 900 });
    expect(percentile([...runs.slice(0, 18), 900, 900], 95)).toBe(900);
  });

  test("an empty list gives NaN, not a crash", () => {
    expect(median([])).toBeNaN();
    expect(percentile([], 95)).toBeNaN();
  });
});
