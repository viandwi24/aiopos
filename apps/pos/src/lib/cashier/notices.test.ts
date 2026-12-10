import { describe, expect, test } from "bun:test";
import type { Mutation } from "@pos/sync";
import { refundedStatus } from "./engine-refund";
import { noticesFrom } from "./openbill-repo";
import type { RefundBasis } from "./refund";

const m = (type: Mutation["type"], id: string, payload: unknown = {}): Mutation =>
  ({ mutation_id: id, device_seq: 1, type, actor_id: "a", payload, created_at: "t" }) as unknown as Mutation;

describe("notices of customers and kasbon", () => {
  test("refusals of customer.upsert, receivable.payment and order.complete reach the cashier", () => {
    const out = noticesFrom([
      { mutation: m("customer.upsert", "m1"), result: "rejected", code: "customer_id_taken" },
      { mutation: m("receivable.payment", "m2"), result: "rejected", code: "unknown_receivable" },
      {
        mutation: m("order.complete", "m3", { order: { id: "o3" } }),
        result: "rejected",
        code: "customer_required",
      },
      {
        mutation: m("order.complete", "m4", { order: { id: "o4" } }),
        result: "needs_review",
        code: "receivable_over_limit",
      },
      { mutation: m("customer.upsert", "m5"), result: "needs_review", code: "phone_taken" },
      // For the owner only: not shown on the tablet.
      { mutation: m("order.complete", "m6"), result: "needs_review", code: "total_mismatch" },
      { mutation: m("receipt.link", "m7"), result: "rejected", code: "token_taken" },
    ]);
    expect(out.map((n) => [n.type, n.kind, n.code])).toEqual([
      ["customer.upsert", "rejected", "customer_id_taken"],
      ["receivable.payment", "rejected", "unknown_receivable"],
      ["order.complete", "rejected", "customer_required"],
      ["order.complete", "review", "receivable_over_limit"],
      ["customer.upsert", "review", "phone_taken"],
    ]);
  });
});

describe("order status after a refund on this device (sales.md refund rule 6)", () => {
  const basis = {
    lines: [
      { id: "l1", qty_milli: 2000, refunded_milli: 0 },
      { id: "l2", qty_milli: 1000, refunded_milli: 1000 },
    ],
  } as unknown as RefundBasis;

  test("everything refunded with this refund is refunded, otherwise partially_refunded", () => {
    expect(refundedStatus(basis, { l1: 1000 })).toBe("partially_refunded");
    expect(refundedStatus(basis, { l1: 2000 })).toBe("refunded");
  });
});
