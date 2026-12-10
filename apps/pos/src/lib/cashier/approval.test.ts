import { describe, expect, test } from "bun:test";
import { approvers, isFresh, mayApprove, toApproval } from "./approval";
import type { StaffRow } from "./staff";

const row = (id: string, over: Partial<StaffRow> = {}): StaffRow => ({
  id,
  display_name: id,
  role: "supervisor",
  pin_hash: "$argon2id$x",
  pin_length: 6,
  permissions: ["order.discount", "cash.pay_out"],
  discount_limit_bp: 2000,
  archived_at: null,
  ...over,
});

describe("approval (CORE-07)", () => {
  test("only active people with the permission (and the limit), never the actor", () => {
    const need = { permission: "order.discount", minDiscountBp: 1500, actorId: "kasir" };
    expect(mayApprove(row("spv"), need)).toBe(true);
    expect(mayApprove(row("kasir"), need)).toBe(false);
    expect(mayApprove(row("low", { discount_limit_bp: 1000 }), need)).toBe(false);
    expect(mayApprove(row("gone", { archived_at: "x" }), need)).toBe(false);
    expect(mayApprove(row("noperm", { permissions: [] }), need)).toBe(false);
    expect(approvers([row("b"), row("a"), row("kasir")], need).map((r) => r.id)).toEqual(["a", "b"]);
    expect(mayApprove(row("x", { discount_limit_bp: 0 }), { permission: "cash.pay_out", actorId: "k" })).toBe(
      true,
    );
  });

  test("a grant is good for 60 seconds (test plan T7.8)", () => {
    const g = { approved_at: "2026-12-09T03:00:00.000Z" };
    expect(isFresh(g, new Date("2026-12-09T03:01:00.000Z"))).toBe(true);
    expect(isFresh(g, new Date("2026-12-09T03:01:00.001Z"))).toBe(false);
    expect(isFresh({ approved_at: "nope" }, new Date())).toBe(false);
  });

  test("the envelope entry names the target", () => {
    const grant = {
      permission: "cash.pay_out",
      approver_id: "spv",
      approver_name: "Spv",
      approved_at: "t",
      approver_limit_bp: 0,
    };
    expect(toApproval(grant, "mv1", "ap1")).toEqual({
      id: "ap1",
      permission: "cash.pay_out",
      approver_id: "spv",
      approved_at: "t",
      target_id: "mv1",
    });
  });
});
