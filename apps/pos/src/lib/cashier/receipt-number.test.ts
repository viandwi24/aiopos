import { describe, expect, test } from "bun:test";
import { dayStamp, formatReceiptNumber, nextReceiptNumber, parseReceiptNumber } from "./receipt-number";

const WIB = "Asia/Jakarta";
const ids = { outlet: "KMG", device: "K1" };

describe("receipt number", () => {
  test("format matches the spec example", () => {
    expect(formatReceiptNumber({ ...ids, date: "261206", seq: 42 })).toBe("KMG-K1-261206-0042");
  });

  test("parse is the inverse of format, and rejects anything else", () => {
    expect(parseReceiptNumber("KMG-K1-261206-0042")).toEqual({
      outlet: "KMG",
      device: "K1",
      date: "261206",
      seq: 42,
    });
    expect(parseReceiptNumber("KMG-K12-261206-10000")?.seq).toBe(10000);
    for (const bad of [
      "",
      "KMG-K1-261206-42",
      "kmg-K1-261206-0042",
      "KMG-X1-261206-0042",
      "A-K1-261206-0001",
    ]) {
      expect(parseReceiptNumber(bad)).toBeNull();
    }
  });

  test("the day follows the business time zone, not UTC", () => {
    // 2026-12-06 17:30 UTC is already 7 December 00.30 in Jakarta.
    const at = new Date("2026-12-06T17:30:00Z");
    expect(dayStamp(at, WIB)).toBe("261207");
    expect(dayStamp(at, "UTC")).toBe("261206");
  });

  test("a fresh day starts at 0001", () => {
    expect(nextReceiptNumber([], ids, new Date("2026-12-06T03:00:00Z"), WIB)).toBe("KMG-K1-261206-0001");
  });

  test("continues after the highest number of today, even with gaps", () => {
    const used = ["KMG-K1-261206-0001", "KMG-K1-261206-0007", "KMG-K1-261206-0003"];
    expect(nextReceiptNumber(used, ids, new Date("2026-12-06T03:00:00Z"), WIB)).toBe("KMG-K1-261206-0008");
  });

  test("the sequence restarts on a new day and ignores other devices and outlets", () => {
    const used = [
      "KMG-K1-261205-0099", // yesterday
      "KMG-K2-261206-0050", // another device
      "BDG-K1-261206-0060", // another outlet
    ];
    expect(nextReceiptNumber(used, ids, new Date("2026-12-06T03:00:00Z"), WIB)).toBe("KMG-K1-261206-0001");
  });

  test("two devices in one outlet never produce the same number", () => {
    const now = new Date("2026-12-06T03:00:00Z");
    const a = nextReceiptNumber([], { outlet: "KMG", device: "K1" }, now, WIB);
    const b = nextReceiptNumber([], { outlet: "KMG", device: "K2" }, now, WIB);
    expect(a).not.toBe(b);
  });

  test("grows past four digits instead of wrapping", () => {
    const used = ["KMG-K1-261206-9999"];
    expect(nextReceiptNumber(used, ids, new Date("2026-12-06T03:00:00Z"), WIB)).toBe("KMG-K1-261206-10000");
  });
});
