import { describe, expect, test } from "bun:test";
import {
  differenceOf,
  needsAttention,
  noteError,
  pageWindow,
  problemTextOf,
  pullProviders,
  qrisProviders,
  routeError,
  statusText,
  statusVariant,
} from "./reconcile-rules.js";

const p = (code: string, qris: boolean, settlement: boolean) => ({
  code,
  qris,
  cancel: true,
  settlement,
  default: false,
});

describe("reconciliation rules", () => {
  test("status words and tones", () => {
    expect(statusText("missing_in_pos")).toBe("Tidak ada di POS");
    expect(statusText("other")).toBe("other");
    expect(statusVariant("matched")).toBe("success");
    expect(statusVariant("amount_mismatch")).toBe("destructive");
    expect(statusVariant("unsettled")).toBe("info");
    expect(needsAttention("unsettled")).toBe(false);
    expect(needsAttention("matched")).toBe(false);
    expect(needsAttention("missing_in_provider")).toBe(true);
  });
  test("difference is provider minus POS, only when both exist", () => {
    expect(differenceOf({ provider_gross: 29000, pos_amount: 30000 })).toBe(-1000);
    expect(differenceOf({ provider_gross: 55000, pos_amount: null })).toBeNull();
    expect(differenceOf({ provider_gross: null, pos_amount: 100 })).toBeNull();
  });
  test("a note is required and short", () => {
    expect(noteError("  ")).not.toBeNull();
    expect(noteError("x".repeat(201))).not.toBeNull();
    expect(noteError("sudah ditagih")).toBeNull();
  });
  test("routes: a fallback needs a different primary", () => {
    expect(routeError("", "mock2")).not.toBeNull();
    expect(routeError("mock", "mock")).not.toBeNull();
    expect(routeError("mock", "mock2")).toBeNull();
    expect(routeError("mock", "")).toBeNull();
    expect(routeError("", "")).toBeNull();
  });
  test("provider pickers", () => {
    const list = [p("mock", true, true), p("cash", false, false), p("x", true, false)];
    expect(qrisProviders(list).map((x) => x.code)).toEqual(["mock", "x"]);
    expect(pullProviders(list).map((x) => x.code)).toEqual(["mock"]);
  });
  test("page window", () => {
    expect(pageWindow(50, 50, 230)).toEqual({ from: 51, to: 100 });
    expect(pageWindow(0, 0, 0)).toEqual({ from: 0, to: 0 });
  });
  test("problems read as sentences", () => {
    expect(problemTextOf({ status: 422, code: "settlement_invalid" })).toContain("tidak valid");
    expect(problemTextOf({ status: 403, code: "forbidden" })).toContain("semua outlet");
  });
});
