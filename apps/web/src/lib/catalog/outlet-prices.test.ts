import { describe, expect, test } from "bun:test";
import { changed, type OutletPrice, overrideOf, readTyped, startText } from "./outlet-prices.js";

const saved: OutletPrice = {
  variant_id: "v1",
  outlet_id: "b",
  outlet_name: "Cabang",
  price: 17500,
  updated_at: "2026-12-09T00:00:00Z",
};

describe("outlet prices", () => {
  test("an override belongs to one variant and one outlet", () => {
    expect(overrideOf([saved], "v1", "b")).toBe(saved);
    expect(overrideOf([saved], "v1", "a")).toBeUndefined();
    expect(overrideOf([saved], "v2", "b")).toBeUndefined();
  });

  test("typed text: empty goes back to the variant's price, rupiah sets, anything else is refused", () => {
    expect(readTyped("")).toEqual({ kind: "clear" });
    expect(readTyped("  ")).toEqual({ kind: "clear" });
    expect(readTyped("17.500")).toEqual({ kind: "set", price: 17500 });
    expect(readTyped("Rp 17500")).toEqual({ kind: "set", price: 17500 });
    expect(readTyped("17,5")).toEqual({ kind: "invalid" });
    expect(readTyped("-1")).toEqual({ kind: "invalid" });
  });

  test("a row needs saving only when it differs from the saved price", () => {
    expect(startText(saved)).toBe("17500");
    expect(startText(undefined)).toBe("");
    expect(changed("17500", saved)).toBe(false);
    expect(changed("18000", saved)).toBe(true);
    expect(changed("", saved)).toBe(true);
    expect(changed("", undefined)).toBe(false);
    expect(changed("abc", undefined)).toBe(true);
  });
});
