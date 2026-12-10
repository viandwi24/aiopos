import { describe, expect, test } from "bun:test";
import { costPreview, parseCount } from "./pure.js";

describe("bundles pure", () => {
  test("a count is a whole number from 1 to 1000", () => {
    expect(parseCount("2")).toBe(2);
    expect(parseCount(" 1000 ")).toBe(1000);
    for (const bad of ["", "0", "1001", "1,5", "-1", "abc"]) expect(parseCount(bad)).toBeNull();
  });
  test("the cost adds quantity times cost and says when a component has none", () => {
    expect(
      costPreview([
        { qty: 2, cost: 6000 },
        { qty: 1, cost: 2500 },
      ]),
    ).toEqual({ total: 14500, complete: true });
    expect(
      costPreview([
        { qty: 2, cost: 6000 },
        { qty: 1, cost: null },
      ]),
    ).toEqual({ total: 12000, complete: false });
    expect(costPreview([])).toEqual({ total: 0, complete: true });
  });
});
