import { describe, expect, test } from "bun:test";
import type { Schemas } from "@pos/contracts";
import { dayIn, daysBefore, deviceHealth, greeting, notSyncedText, trend } from "./summary.js";

type Device = Schemas["Device"];

describe("business-local day", () => {
  test("the day follows the business zone, not UTC", () => {
    // 18:30 UTC on 8 Dec is already 9 Dec in Jakarta (UTC+7) and Jayapura (UTC+9).
    const at = new Date(Date.UTC(2026, 11, 8, 18, 30));
    expect(dayIn("Asia/Jakarta", at)).toBe("2026-12-09");
    expect(dayIn("Asia/Jayapura", at)).toBe("2026-12-09");
    expect(dayIn("UTC", at)).toBe("2026-12-08");
  });

  test("an unknown zone falls back to Jakarta instead of throwing", () => {
    expect(dayIn("Not/AZone", new Date(Date.UTC(2026, 11, 8, 18, 30)))).toBe("2026-12-09");
  });

  test("the day before, across months and years", () => {
    expect(daysBefore("2026-12-09", 1)).toBe("2026-12-08");
    expect(daysBefore("2026-03-01", 1)).toBe("2026-02-28");
    expect(daysBefore("2027-01-01", 1)).toBe("2026-12-31");
  });

  test("greeting by the business hour", () => {
    expect(greeting("Asia/Jakarta", new Date(Date.UTC(2026, 11, 9, 1)))).toBe("Selamat pagi");
    expect(greeting("Asia/Jakarta", new Date(Date.UTC(2026, 11, 9, 14)))).toBe("Selamat malam");
  });
});

describe("trend against yesterday", () => {
  test("one decimal with a comma, minus sign U+2212", () => {
    expect(trend(112_400, 100_000)).toEqual({ direction: "up", text: "+12,4%" });
    expect(trend(97_000, 100_000)).toEqual({ direction: "down", text: "−3%" });
    expect(trend(100, 100)).toEqual({ direction: "flat", text: "0%" });
    expect(trend(300, 100)).toEqual({ direction: "up", text: "+200%" });
  });

  test("nothing to compare with when yesterday was zero", () => {
    expect(trend(5, 0)).toBeNull();
  });
});

describe("tablets", () => {
  const device = (over: Partial<Device>): Device => ({
    id: "d",
    code: "K1",
    name: "Tablet",
    role: "cashier",
    platform: "android",
    outlet_id: "o",
    paired_at: "2026-12-01T00:00:00Z",
    status: "active",
    pending_mutations: 0,
    held_mutations: 0,
    idle: false,
    ...over,
  });

  test("revoked tablets do not count", () => {
    expect(
      deviceHealth([
        device({}),
        device({ idle: true, pending_mutations: 3 }),
        device({ status: "revoked", pending_mutations: 9, idle: false }),
      ]),
    ).toEqual({ active: 2, idle: 1, unsynced: 1, pendingTotal: 3 });
  });

  test("a note only when the server named unsent tablets", () => {
    expect(notSyncedText(undefined)).toBeNull();
    expect(notSyncedText([])).toBeNull();
    expect(notSyncedText(["K1", "K2"])).toContain("2 tablet");
  });
});
