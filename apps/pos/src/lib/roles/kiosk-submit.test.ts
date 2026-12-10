import { describe, expect, test } from "bun:test";
import { canSend, outcomeOf, rejectKey, SLOW_MS, slow } from "./kiosk-submit";

const answer = (result: string, code?: string, id = "o1", type = "kiosk.order.submit") => ({
  mutation: { type, payload: { id } },
  result,
  ...(code ? { code } : {}),
});

describe("what became of the order", () => {
  test("only applied (or a duplicate) is a success", () => {
    expect(outcomeOf(answer("applied"), "o1", "K3-005")).toEqual({ kind: "applied", label: "K3-005" });
    expect(outcomeOf(answer("duplicate"), "o1", "K3-005")?.kind).toBe("applied");
  });
  test("a rejection carries its code and is never a success", () => {
    expect(outcomeOf(answer("rejected", "module_not_active"), "o1", "K3-005")).toEqual({
      kind: "rejected",
      code: "module_not_active",
    });
    expect(outcomeOf(answer("needs_review"), "o1", "K3-005")?.kind).toBe("rejected");
  });
  test("retry, other orders and other mutations say nothing", () => {
    expect(outcomeOf(answer("retry"), "o1", "x")).toBeNull();
    expect(outcomeOf(answer("applied", undefined, "o2"), "o1", "x")).toBeNull();
    expect(outcomeOf(answer("applied", undefined, "o1", "device.heartbeat"), "o1", "x")).toBeNull();
  });
  test.each([
    "module_not_active",
    "qr_closed",
    "kiosk_pending_limit",
    "kiosk_rate_limited",
    "unknown_item",
    "invalid_selection",
  ])("%s has words", (c) => {
    expect(rejectKey(c)).toBe(c as never);
  });
  test("an unknown code is the generic message", () => expect(rejectKey("boom")).toBe("generic"));
  test("slow waiting asks for staff", () => {
    expect(slow({ kind: "waiting", label: "x", since: 0 }, SLOW_MS - 1)).toBe(false);
    expect(slow({ kind: "waiting", label: "x", since: 0 }, SLOW_MS)).toBe(true);
  });
  test("the send button needs the module on", () => {
    expect(canSend(["fnb.tables"])).toBe(false);
    expect(canSend(["fnb.tables", "fnb.qr_order"])).toBe(true);
  });
});
