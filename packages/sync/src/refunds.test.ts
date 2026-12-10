import { describe, expect, test } from "bun:test";
import { computeOrder, refundOrder, splitRefund } from "@pos/contracts";
import type { OrderVoidPayload, RefundCreatePayload } from "./refunds";
import { REFUND_REASONS, VOID_REASONS } from "./refunds";

// Payloads built the way the cashier should, type-checked against the generated contract.
describe("refund.create payload", () => {
  test("a partial refund of a mixed-payment order fits the contract", () => {
    const order = computeOrder({
      lines: [
        { unit_price: 15000, qty_milli: 2000 },
        { unit_price: 20000, qty_milli: 1000 },
      ],
      tax_rate_bp: 1100,
    });
    const refund = refundOrder({
      lines: order.lines.map((l, i) => ({
        net: l.net,
        qty_milli: [2000, 1000][i],
        qty_milli_now: i === 0 ? 1000 : 0,
      })),
      service_charge_total: order.service_charge_total,
      tax_total: order.tax_total,
      rounding: order.rounding,
    });
    // 15.000 + 11% tax back, split over a cash 20.000 and a card 35.500 payment.
    expect(refund.total).toBe(16650);
    const [cash, card] = splitRefund(refund.total, [20000, order.total - 20000]);
    expect(cash + card).toBe(refund.total);
    const payload: RefundCreatePayload = {
      refund: {
        id: "r",
        order_id: "o",
        shift_id: "s",
        reason_code: "returned",
        restock: true,
        total: refund.total,
      },
      lines: [{ id: "rl", order_line_id: "l1", qty: 1 }],
      payments: [
        { id: "p1", method_code: "cash", amount: cash },
        { id: "p2", method_code: "card", amount: card, reference: "EDC 123" },
      ],
    };
    expect(payload.payments.reduce((s, p) => s + p.amount, 0)).toBe(refund.total);
    expect(REFUND_REASONS).toContain(payload.refund.reason_code);
  });
});

describe("order.void payload", () => {
  test("whole order or some lines", () => {
    const whole: OrderVoidPayload = { order_id: "o", reason_code: "customer_cancelled" };
    const lines: OrderVoidPayload = {
      order_id: "o",
      line_ids: ["l1"],
      reason_code: "other",
      reason_note: "tumpah",
    };
    expect(VOID_REASONS).toContain(whole.reason_code);
    expect(lines.line_ids).toHaveLength(1);
  });
});
