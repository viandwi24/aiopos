import { describe, expect, test } from "bun:test";
import { available, listingStatus, MAX_BUFFER, parseBuffer, suggestionCount } from "./pure.js";

describe("parseBuffer", () => {
  test("whole numbers, empty is zero", () => {
    expect(parseBuffer("")).toBe(0);
    expect(parseBuffer(" 5 ")).toBe(5);
    expect(parseBuffer(String(MAX_BUFFER))).toBe(MAX_BUFFER);
  });
  test("rejects decimals, negatives, text and too large", () => {
    for (const bad of ["1,5", "1.5", "-1", "abc", String(MAX_BUFFER + 1), "12345678"])
      expect(parseBuffer(bad)).toBeNull();
  });
});

describe("listingStatus", () => {
  const base = {
    variant: { track_stock: true },
    sync_enabled: true,
    push_status: "never" as const,
    pending: false,
    dead: false,
  };
  test("what stops the sync comes before what it did", () => {
    expect(listingStatus({ ...base, variant: null }).key).toBe("unmapped");
    expect(listingStatus({ ...base, variant: { track_stock: false } }).key).toBe("untracked");
    expect(listingStatus({ ...base, sync_enabled: false }).key).toBe("paused");
    expect(listingStatus({ ...base, dead: true, push_status: "failed" })).toEqual({
      key: "dead",
      tone: "fail",
    });
    expect(listingStatus({ ...base, push_status: "failed" }).key).toBe("failed");
    expect(listingStatus({ ...base, pending: true, push_status: "ok" }).key).toBe("waiting");
    expect(listingStatus({ ...base, push_status: "ok" })).toEqual({ key: "ok", tone: "ok" });
    expect(listingStatus(base).key).toBe("never");
  });
});

test("suggestionCount counts unmapped listings with a suggestion", () => {
  expect(
    suggestionCount([
      { variant: null, suggestion: {} },
      { variant: {}, suggestion: null },
      { variant: null, suggestion: null },
    ]),
  ).toBe(1);
});

test("available never goes below zero", () => {
  expect(available(22, 3)).toBe(19);
  expect(available(2, 3)).toBe(0);
  expect(available(-5, 0)).toBe(0);
  expect(available(7.9, 2)).toBe(5);
});
