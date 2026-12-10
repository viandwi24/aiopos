import { describe, expect, test } from "bun:test";
import type { Device } from "./api.js";
import {
  countdown,
  groupCode,
  idleNotice,
  idleSummary,
  lastSeenText,
  lastSyncAt,
  msLeft,
  reinstalledNotice,
} from "./summary.js";

const NOW = Date.parse("2026-12-09T10:00:00Z");
const ago = (ms: number) => new Date(NOW - ms).toISOString();

describe("lastSeenText", () => {
  test("never, just now, minutes, hours, days", () => {
    expect(lastSeenText(null, NOW)).toBe("Belum pernah");
    expect(lastSeenText(ago(20_000), NOW)).toBe("Baru saja");
    expect(lastSeenText(ago(5 * 60_000), NOW)).toBe("5 menit lalu");
    expect(lastSeenText(ago(3 * 3_600_000), NOW)).toBe("3 jam lalu");
    expect(lastSeenText(ago(50 * 3_600_000), NOW)).toBe("2 hari lalu");
  });
});

describe("pairing code clock", () => {
  test("counts down and stops at zero", () => {
    const expires = new Date(NOW + 10 * 60_000).toISOString();
    expect(countdown(msLeft(expires, NOW))).toBe("10:00");
    expect(countdown(msLeft(expires, NOW + 9 * 60_000 + 1_500))).toBe("0:59");
    expect(msLeft(expires, NOW + 11 * 60_000)).toBe(0);
    expect(countdown(0)).toBe("0:00");
  });
  test("groups six digits in two", () => {
    expect(groupCode("482913")).toBe("482 913");
    expect(groupCode("12")).toBe("12");
  });
});

const device = (extra: Partial<Device> = {}): Device => ({
  id: "d1",
  code: "K1",
  name: "Kasir depan",
  role: "cashier",
  platform: "ios_web",
  outlet_id: "o1",
  paired_at: ago(10 * 86_400_000),
  idle: false,
  pending_mutations: 0,
  held_mutations: 0,
  status: "active",
  ...extra,
});

describe("idle and re-paired tablets (#128)", () => {
  test("the last sync is the later of push and pull", () => {
    expect(lastSyncAt(device())).toBeNull();
    expect(lastSyncAt(device({ last_push_at: ago(5 * 86_400_000), last_pull_at: ago(4 * 86_400_000) }))).toBe(
      ago(4 * 86_400_000),
    );
    expect(lastSyncAt(device({ last_push_at: ago(2 * 86_400_000), last_pull_at: null }))).toBe(
      ago(2 * 86_400_000),
    );
  });
  test("the idle line names the limit and when it last synced", () => {
    const text = idleNotice(device({ idle: true, last_push_at: ago(5 * 86_400_000) }), 3, NOW);
    expect(text).toContain("lebih dari 3 hari");
    expect(text).toContain("5 hari lalu");
    expect(idleNotice(device({ idle: true }), 3, NOW)).toContain("terakhir sinkron belum pernah");
  });
  test("a re-paired tablet is only a guess, and names the newer one when it is known", () => {
    const old = device({ replaced_by_device_id: "d2" });
    const fresh = device({ id: "d2", code: "K2" });
    expect(reinstalledNotice(old, [old, fresh])).toContain("tablet K2");
    expect(reinstalledNotice(old, [old])).toContain("Mungkin dipasang ulang");
    expect(reinstalledNotice(old, [old])).not.toContain("K2");
    expect(reinstalledNotice(fresh, [old, fresh])).toBeNull();
  });
  test("the summary counts idle tablets and is empty when none is idle", () => {
    expect(idleSummary([device()])).toBeNull();
    expect(idleSummary([device({ idle: true })])).toContain("1 tablet diam");
    expect(idleSummary([device({ idle: true }), device({ id: "d2", idle: true })])).toContain(
      "2 tablet diam",
    );
  });
});
