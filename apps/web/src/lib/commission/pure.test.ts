import { describe, expect, test } from "bun:test";
import { commissionOf, daysInclusive, lastMonth, monthToDate, parsePercent, percentText } from "./pure.js";

describe("percent text", () => {
  test("basis points read as a percent a person would write", () => {
    expect(percentText(250)).toBe("2,5");
    expect(percentText(1000)).toBe("10");
    expect(percentText(5)).toBe("0,05");
    expect(percentText(0)).toBe("0");
    expect(percentText(10000)).toBe("100");
    expect(percentText(1234)).toBe("12,34");
  });

  test("a typed percent becomes basis points, comma or point", () => {
    expect(parsePercent("2,5")).toBe(250);
    expect(parsePercent("2.5")).toBe(250);
    expect(parsePercent(" 10 % ")).toBe(1000);
    expect(parsePercent("0,05")).toBe(5);
    expect(parsePercent("100")).toBe(10000);
    expect(parsePercent("0")).toBe(0);
  });

  test("anything that is not a percent from 0 to 100 with two decimals is refused", () => {
    for (const bad of ["", "abc", "-1", "100,01", "101", "1,234", "1,", ",5", "1e2"])
      expect(parsePercent(bad)).toBeNull();
  });

  test("a percent survives the round trip", () => {
    for (const bp of [0, 1, 5, 99, 100, 250, 1234, 9999, 10000])
      expect(parsePercent(percentText(bp))).toBe(bp);
  });
});

describe("commission rounding (the server's rule 11)", () => {
  test("half goes up, per whole rupiah", () => {
    expect(commissionOf(15000, 5)).toBe(8); // 7,5
    expect(commissionOf(30000, 5)).toBe(15);
    expect(commissionOf(50, 500)).toBe(3); // 2,5
    expect(commissionOf(9, 500)).toBe(0); // 0,45
    expect(commissionOf(12345, 250)).toBe(309); // 308,625
    expect(commissionOf(12345, 10000)).toBe(12345);
  });

  test("nothing for a zero or negative base or rate, and no overflow", () => {
    expect(commissionOf(0, 500)).toBe(0);
    expect(commissionOf(-100, 500)).toBe(0);
    expect(commissionOf(100, 0)).toBe(0);
    expect(commissionOf(900_000_000_000_000, 10000)).toBe(900_000_000_000_000);
  });
});

describe("ranges", () => {
  test("month to date and the month before", () => {
    expect(monthToDate("2026-12-10")).toEqual({ from: "2026-12-01", to: "2026-12-10" });
    expect(lastMonth("2026-12-10")).toEqual({ from: "2026-11-01", to: "2026-11-30" });
    expect(lastMonth("2026-01-05")).toEqual({ from: "2025-12-01", to: "2025-12-31" });
  });

  test("days are counted with both ends", () => {
    expect(daysInclusive("2026-12-01", "2026-12-01")).toBe(1);
    expect(daysInclusive("2026-12-01", "2026-12-10")).toBe(10);
    expect(daysInclusive("2026-01-01", "2026-12-31")).toBe(365);
  });
});
