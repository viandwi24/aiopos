import { describe, expect, test } from "bun:test";
import { canSimulate, isOrderId, linkError, reasonText, refundError, statusText } from "./rules.js";

describe("payments rules", () => {
  test("link needs an order uuid", () => {
    expect(linkError("  ", "")).not.toBeNull();
    expect(linkError("KSM-K3-0003", "")).toBeNull();
    expect(isOrderId("KSM-K3-0003")).toBe(false);
    expect(isOrderId("0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b")).toBe(true);
    expect(linkError("0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", "")).toBeNull();
    expect(linkError("0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", "x".repeat(201))).not.toBeNull();
  });
  test("refund needs a note", () => {
    expect(refundError("  ")).not.toBeNull();
    expect(refundError("transfer BCA")).toBeNull();
  });
  test("texts fall back to the code", () => {
    expect(reasonText("paid_after_close")).toContain("dibatalkan");
    expect(reasonText("other")).toBe("other");
    expect(statusText("pending")).toBe("Menunggu bayar");
  });
  test("simulator only for mock intents not yet paid", () => {
    expect(canSimulate({ provider_code: "mock", status: "pending" })).toBe(true);
    expect(canSimulate({ provider_code: "mock", status: "captured" })).toBe(false);
    expect(canSimulate({ provider_code: "other", status: "pending" })).toBe(false);
  });
});
