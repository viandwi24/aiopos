import { describe, expect, test } from "bun:test";
import { computeOrder, settlePayments } from "@pos/contracts";
import type { OrderCompletePayload } from "./sales";

// A payload built the way the cashier should: discounts as rows, amounts from the shared engine,
// a cash and a card payment (CORE-12, CORE-19). Type-checked against the generated contract.
describe("order.complete payload", () => {
  test("discounts and mixed payments fit the contract", () => {
    const calc = computeOrder({
      lines: [
        { unit_price: 15000, qty_milli: 2000 },
        { unit_price: 20000, qty_milli: 1000 },
      ],
      order_discount: { kind: "percent", value: 1000 },
      tax_rate_bp: 1100,
    });
    const paid = settlePayments(calc.total, [
      { kind: "cash", tendered: 20000 },
      { kind: "other", tendered: calc.total - 20000 },
    ]);
    const at = "2026-12-09T03:00:00Z";
    const payload: OrderCompletePayload = {
      order: {
        id: "o",
        number: "KMG-K1-261209-0001",
        channel: "pos",
        order_type: "takeaway",
        tax_rate_bp: 1100,
        tax_inclusive: false,
        tax_includes_service: false,
        service_charge_bp: 0,
        rounding_mode: "none",
        rounding_unit: 100,
        subtotal: calc.subtotal,
        discount_total: calc.discount_total,
        service_charge_total: calc.service_charge_total,
        tax_total: calc.tax_total,
        rounding: calc.rounding,
        total: calc.total,
        created_by: "c",
        created_at: at,
      },
      lines: calc.lines.map((l, i) => ({
        id: `l${i}`,
        variant_id: "v",
        product_name: "Kopi",
        qty: i === 0 ? 2 : 1,
        unit_price: i === 0 ? 15000 : 20000,
        ...l,
      })),
      discounts: [
        { id: "d", order_line_id: null, kind: "percent", value: 1000, amount: calc.order_discount },
      ],
      payments: [
        { id: "p1", method_code: "cash", amount: paid.payments[0].amount, tendered: 20000, change_due: 0 },
        { id: "p2", method_code: "card", amount: paid.payments[1].amount, reference: "123456" },
      ],
    };
    expect(calc.total).toBe(49950);
    expect(paid.remaining).toBe(0);
    expect(payload.payments.reduce((s, p) => s + p.amount, 0)).toBe(calc.total);
  });
});
