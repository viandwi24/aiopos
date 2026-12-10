import { describe, expect, test } from "bun:test";
import {
  consentCardVisible,
  futureInstant,
  parseDays,
  parseSpend,
  previewText,
  sampleMessage,
  segmentOf,
} from "./pure.js";

describe("filters", () => {
  test("days are whole numbers 1..3650", () => {
    expect(parseDays("30")).toBe(30);
    expect(parseDays(" 3650 ")).toBe(3650);
    for (const bad of ["", "0", "3651", "1.5", "-3", "abc", "12345"]) expect(parseDays(bad)).toBeNull();
  });
  test("spend is whole rupiah above zero", () => {
    expect(parseSpend("100.000")).toBe(100000);
    expect(parseSpend("100000")).toBe(100000);
    for (const bad of ["", "0", "1,5", "-1", "1e3"]) expect(parseSpend(bad)).toBeNull();
  });
  test("a segment from the form", () => {
    expect(segmentOf({ visit: "any", days: "x", minSpend: "", kasbon: false })).toEqual({
      ok: true,
      segment: {},
    });
    expect(segmentOf({ visit: "not", days: "30", minSpend: "50.000", kasbon: true })).toEqual({
      ok: true,
      segment: { not_visited_within_days: 30, min_spend: 50000, has_kasbon: true },
    });
    expect(segmentOf({ visit: "within", days: "0", minSpend: "", kasbon: false })).toEqual({
      ok: false,
      field: "days",
    });
    expect(segmentOf({ visit: "any", days: "30", minSpend: "abc", kasbon: false })).toEqual({
      ok: false,
      field: "minSpend",
    });
  });
});

describe("texts", () => {
  test("the preview says how many will not be reached", () => {
    expect(previewText({ eligible: 0, matching: 4 })).toContain("Belum ada");
    expect(previewText({ eligible: 3, matching: 3 })).toBe("3 pelanggan akan menerima pesan");
    expect(previewText({ eligible: 3, matching: 5 })).toContain("2 belum setuju");
  });
  test("the sample fills the placeholders", () => {
    expect(sampleMessage("Halo {nama}, promo di {usaha}", "Kopi Kita")).toBe("Halo Sari, promo di Kopi Kita");
  });
  test("a schedule must be a future local time", () => {
    const now = new Date("2026-12-09T10:00:00");
    expect(futureInstant("2026-12-09T09:00", now)).toBeNull();
    expect(futureInstant("nope", now)).toBeNull();
    expect(futureInstant("2026-12-10T09:00", now)).toBe(new Date("2026-12-10T09:00").toISOString());
  });
});

describe("consent card visibility", () => {
  const on = { loaded: true, items: [{ key: "crm.broadcast", status: "active" }] };
  test("shown only with permission, loaded modules and the module on", () => {
    expect(consentCardVisible(true, on)).toBe(true);
    expect(
      consentCardVisible(true, { loaded: true, items: [{ key: "crm.broadcast", status: "trial" }] }),
    ).toBe(true);
    expect(consentCardVisible(false, on)).toBe(false);
    expect(consentCardVisible(true, { ...on, loaded: false })).toBe(false);
    expect(
      consentCardVisible(true, { loaded: true, items: [{ key: "crm.broadcast", status: "disabled" }] }),
    ).toBe(false);
    expect(consentCardVisible(true, { loaded: true, items: [{ key: "loyalty", status: "active" }] })).toBe(
      false,
    );
  });
});
