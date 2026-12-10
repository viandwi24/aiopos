import { describe, expect, test } from "bun:test";
import {
  applyOrder,
  type DiscountPreset,
  moveId,
  nameProblem,
  ordered,
  parseValue,
  presetProblemText,
  valueInput,
  valueText,
} from "./rules.js";

function preset(id: string, sort: number, over: Partial<DiscountPreset> = {}): DiscountPreset {
  return {
    id,
    name: id.toUpperCase(),
    kind: "percent",
    value: 1000,
    scope: "both",
    enabled: true,
    sort,
    ...over,
  };
}

const list = [preset("b", 1), preset("a", 0), preset("c", 2)];
const rp = (n: number) => `Rp${n}`;

describe("PAR-02 discount preset rules", () => {
  test("ordered by sort then name", () => {
    expect(ordered(list).map((x) => x.id)).toEqual(["a", "b", "c"]);
  });

  test("moveId swaps neighbours and stays put at the ends", () => {
    expect(moveId(list, "b", -1)).toEqual(["b", "a", "c"]);
    expect(moveId(list, "a", -1)).toEqual(["a", "b", "c"]);
    expect(moveId(list, "c", 1)).toEqual(["a", "b", "c"]);
    expect(moveId(list, "zz", 1)).toEqual(["a", "b", "c"]);
  });

  test("applyOrder rewrites sort and skips unknown ids", () => {
    expect(applyOrder(list, ["c", "a", "zz"]).map((x) => [x.id, x.sort])).toEqual([
      ["c", 0],
      ["a", 1],
    ]);
  });

  test("a percent is typed as percent and stored as basis points, an amount as rupiah", () => {
    expect(parseValue("percent", "10")).toBe(1000);
    expect(parseValue("percent", "12,5")).toBe(1250);
    expect(parseValue("percent", "0")).toBeNull();
    expect(parseValue("percent", "100,01")).toBeNull();
    expect(parseValue("percent", "abc")).toBeNull();
    expect(parseValue("amount", "5.000")).toBe(5000);
    expect(parseValue("amount", "0")).toBeNull();
    expect(parseValue("amount", "1,5")).toBeNull();
  });

  test("the form shows a stored value the way it is typed, and the list shows it with its unit", () => {
    expect(valueInput("percent", 1250)).toBe("12,5");
    expect(valueInput("amount", 5000)).toBe("5000");
    expect(valueText({ kind: "percent", value: 1000 }, rp)).toBe("10%");
    expect(valueText({ kind: "amount", value: 5000 }, rp)).toBe("Rp5000");
  });

  test("a name is required, bounded and unique in any letter case, except for the preset itself", () => {
    expect(nameProblem("  ", list)).not.toBeNull();
    expect(nameProblem("x".repeat(61), list)).not.toBeNull();
    expect(nameProblem("a", list)).not.toBeNull();
    expect(nameProblem("a", list, "a")).toBeNull();
    expect(nameProblem("Baru", list)).toBeNull();
  });

  test("refusals have an Indonesian sentence", () => {
    const text = presetProblemText({ status: 409, code: "discount_preset_name_taken" } as never);
    expect(text).toContain("diskon");
  });
});
