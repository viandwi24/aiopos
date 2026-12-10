import { describe, expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { computeOrder, type OrderInput } from "./money";
import { type RefundInput, type RefundResult, refundOrder, splitRefund } from "./refund";

// The "refunds" part of the money vectors (V11 on): refunds made one after another on the order of
// the vector. Same harness as apps/api/internal/core/sales/money/refund_test.go.
interface RefundStep {
  lines: { line: number; qty_milli: number }[];
  expected: RefundResult;
  split?: { paid: number[]; expected: number[] };
}

const dir = join(import.meta.dir, "../../test-vectors/money");
const vectors = readdirSync(dir)
  .filter((f) => f.endsWith(".json"))
  .map(
    (f) =>
      JSON.parse(readFileSync(join(dir, f), "utf8")) as {
        id: string;
        input: OrderInput;
        refunds?: RefundStep[];
      },
  )
  .filter((v) => (v.refunds ?? []).length > 0);

describe("refund vectors", () => {
  test("vectors exist", () => {
    expect(vectors.length).toBeGreaterThanOrEqual(2);
  });
  for (const v of vectors) {
    test(v.id, () => {
      const order = computeOrder(v.input);
      const input: RefundInput = {
        lines: order.lines.map((l, i) => ({
          net: l.net,
          qty_milli: v.input.lines[i].qty_milli,
          tax_exempt: v.input.lines[i].tax_exempt === true,
          fee_flag: v.input.lines[i].fee_flag === true,
          refunded_qty_milli: 0,
          refunded_amount: 0,
          qty_milli_now: 0,
        })),
        service_charge_total: order.service_charge_total,
        tax_total: order.tax_total,
        rounding: order.rounding,
        tax_inclusive: v.input.tax_inclusive === true,
        refunded_service_charge: 0,
        refunded_tax: 0,
        ...(order.fee_lines
          ? {
              fee_amounts: order.fee_lines,
              refunded_fee_amounts: order.fee_lines.map(() => 0),
              fee_flag_only: (v.input.fees ?? []).map((f) => f.flag_only === true),
            }
          : {}),
        ...(order.tax_lines
          ? { tax_amounts: order.tax_lines, refunded_tax_amounts: order.tax_lines.map(() => 0) }
          : {}),
      };
      let sum = 0;
      const steps = v.refunds ?? [];
      for (const step of steps) {
        for (const l of input.lines) l.qty_milli_now = 0;
        for (const l of step.lines) input.lines[l.line].qty_milli_now += l.qty_milli;
        const got = refundOrder(input);
        expect(got).toEqual(step.expected);
        if (step.split) expect(splitRefund(got.total, step.split.paid)).toEqual(step.split.expected);
        input.lines.forEach((l, i) => {
          l.refunded_qty_milli = (l.refunded_qty_milli ?? 0) + l.qty_milli_now;
          l.refunded_amount = (l.refunded_amount ?? 0) + got.lines[i].amount;
        });
        input.refunded_service_charge = (input.refunded_service_charge ?? 0) + got.service_charge;
        input.refunded_tax = (input.refunded_tax ?? 0) + got.tax;
        got.fee_parts?.forEach((p, i) => {
          if (input.refunded_fee_amounts) input.refunded_fee_amounts[i] += p;
        });
        got.tax_parts?.forEach((p, i) => {
          if (input.refunded_tax_amounts) input.refunded_tax_amounts[i] += p;
        });
        if (got.tax_parts) expect(got.tax_parts.reduce((a, b) => a + b, 0)).toBe(got.tax);
        if (got.fee_parts) expect(got.fee_parts.reduce((a, b) => a + b, 0)).toBe(got.fee_total ?? 0);
        sum += got.total;
        expect(got.total).toBeGreaterThan(0);
        expect(sum).toBeLessThanOrEqual(order.total);
      }
      if (steps[steps.length - 1].expected.full) expect(sum).toBe(order.total);
    });
  }
});

describe("refundOrder", () => {
  test("nothing asked, nothing back", () => {
    const got = refundOrder({
      lines: [{ net: 1000, qty_milli: 1000, qty_milli_now: 0 }],
      service_charge_total: 50,
      tax_total: 110,
      rounding: 0,
    });
    expect(got.total).toBe(0);
    expect(got.full).toBe(false);
  });
});
