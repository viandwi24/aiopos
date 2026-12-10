import { describe, expect, test } from "bun:test";
import { daysIn, monthStart, parseRupiah, rangeOk, todayIn } from "./api.js";

describe("accounting helpers", () => {
  test("today in the business time zone, not UTC", () => {
    const now = new Date("2026-12-09T20:30:00Z");
    expect(todayIn("Asia/Jakarta", now)).toBe("2026-12-10");
    expect(todayIn("UTC", now)).toBe("2026-12-09");
    expect(monthStart("2026-12-10")).toBe("2026-12-01");
  });

  test("a range is at most 732 days and never backwards", () => {
    expect(daysIn("2026-12-01", "2026-12-01")).toBe(1);
    expect(rangeOk("2026-12-01", "2026-12-31")).toBe(true);
    expect(rangeOk("2026-12-02", "2026-12-01")).toBe(false);
    expect(rangeOk("2024-01-01", "2026-12-31")).toBe(false);
    expect(rangeOk("kemarin", "2026-12-31")).toBe(false);
  });

  test("rupiah are whole numbers", () => {
    expect(parseRupiah("1.500.000")).toBe(1500000);
    expect(parseRupiah("")).toBe(0);
    expect(parseRupiah("12,5")).toBeNull();
    expect(parseRupiah("-3")).toBeNull();
  });
});
