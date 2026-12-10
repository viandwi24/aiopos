import { describe, expect, test } from "bun:test";
import { nameTaken, parsePercent, parsePrice, percentText, priceChanges, validName } from "./rules";

describe("commission", () => {
  test("percent text to basis points, integer maths", () => {
    expect(parsePercent("")).toBe(0);
    expect(parsePercent("20")).toBe(2000);
    expect(parsePercent("17,5")).toBe(1750);
    expect(parsePercent("17.25")).toBe(1725);
    expect(parsePercent("100")).toBe(10_000);
    expect(parsePercent("100,01")).toBeNull();
    expect(parsePercent("-1")).toBeNull();
    expect(parsePercent("1,234")).toBeNull();
    expect(parsePercent("abc")).toBeNull();
  });

  test("basis points back to the text typed", () => {
    expect(percentText(0)).toBe("");
    expect(percentText(2000)).toBe("20");
    expect(percentText(1750)).toBe("17,5");
    expect(percentText(1725)).toBe("17,25");
    expect(parsePercent(percentText(1725))).toBe(1725);
  });
});

describe("prices", () => {
  test("whole rupiah as typed, empty means no channel price", () => {
    expect(parsePrice("25000")).toBe(25_000);
    expect(parsePrice("Rp 25.000")).toBe(25_000);
    expect(parsePrice("")).toBeNull();
    expect(parsePrice("2,5")).toBeUndefined();
    expect(parsePrice("2000000001")).toBeUndefined();
  });

  test("only the changed prices are sent; clearing a saved price sends null", () => {
    const saved = { a: 10_000, b: 20_000 };
    expect(priceChanges({ a: "10000", b: "21000", c: "5000", d: "" }, saved)).toEqual([
      { variant_id: "b", price: 21_000 },
      { variant_id: "c", price: 5000 },
    ]);
    expect(priceChanges({ a: "" }, saved)).toEqual([{ variant_id: "a", price: null }]);
    expect(priceChanges({ a: "x" }, saved)).toBeNull();
  });
});

describe("names", () => {
  test("1 to 40 characters, unique among active channels without case", () => {
    expect(validName("  ")).toBe(false);
    expect(validName("GoFood")).toBe(true);
    expect(validName("x".repeat(41))).toBe(false);
    const list = [
      { id: "1", name: "GoFood", archived: false },
      { id: "2", name: "Lama", archived: true },
    ];
    expect(nameTaken(" gofood ", list)).toBe(true);
    expect(nameTaken("gofood", list, "1")).toBe(false);
    expect(nameTaken("lama", list)).toBe(false);
  });
});
