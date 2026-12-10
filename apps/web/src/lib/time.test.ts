import { describe, expect, test } from "bun:test";
import { clockIn, dateIn, dateTimeIn, isDay } from "./time.js";

describe("moments in the business zone", () => {
  // 18:30 UTC on 8 Dec is 01.30 on 9 Dec in Jakarta.
  const iso = "2026-12-08T18:30:00Z";

  test("date and time follow the business zone, 24 hours with a dot", () => {
    expect(clockIn(iso, "Asia/Jakarta")).toBe("01.30");
    expect(dateIn(iso, "Asia/Jakarta")).toBe("9 Des 2026");
    expect(dateTimeIn(iso, "Asia/Jakarta")).toBe("9 Des 2026 01.30");
    expect(dateIn(iso, "UTC")).toBe("8 Des 2026");
  });

  test("an unknown zone falls back to Jakarta; empty or bad values give empty text", () => {
    expect(clockIn(iso, "Not/AZone")).toBe("01.30");
    expect(clockIn(null, "Asia/Jakarta")).toBe("");
    expect(dateTimeIn("nope", "Asia/Jakarta")).toBe("");
  });

  test("calendar days", () => {
    expect(isDay("2026-12-09")).toBe(true);
    expect(isDay("2026-02-30")).toBe(false);
    expect(isDay("9-12-2026")).toBe(false);
  });
});
