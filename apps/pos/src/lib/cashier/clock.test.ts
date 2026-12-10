import { expect, test } from "bun:test";
import { formatClock } from "./clock";

test("24-hour with a dot, in the business time zone", () => {
  expect(formatClock("2026-12-09T01:05:00.000Z", "Asia/Jakarta")).toBe("08.05");
  expect(formatClock("2026-12-09T15:30:00.000Z", "Asia/Makassar")).toBe("23.30");
});

test("nothing for a missing or broken time", () => {
  expect(formatClock(null, "Asia/Jakarta")).toBe("");
  expect(formatClock("kemarin", "Asia/Jakarta")).toBe("");
  expect(formatClock("2026-12-09T01:05:00.000Z", "Not/AZone")).toBe("");
});
