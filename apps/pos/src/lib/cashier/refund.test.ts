import { describe, expect, test } from "bun:test";
import type { Row } from "@pos/sync";
import {
  buildRefund,
  checkRefund,
  computeRefund,
  defaultRefundOut,
  type RefundDraft,
  refundBasis,
} from "./refund";
import type { SalePayment } from "./types";

const order: Row = {
  id: "o1",
  number: "KMG-K1-261209-0001",
  status: "paid",
  order_type: "dine_in",
  tax_rate_bp: 1000,
  tax_inclusive: false,
  tax_includes_service: false,
  service_charge_bp: 0,
  rounding_mode: "none",
  rounding_unit: 1,
  subtotal: 50_000,
  service_charge_total: 0,
  tax_total: 5_000,
  rounding: 0,
  total: 55_000,
  paid_total: 55_000,
  ext: { service_order_types: [] },
};

const lines: Row[] = [
  { id: "a", product_name: "Kopi", qty_milli: 2000, unit_price: 15_000, status: "active" },
  { id: "b", product_name: "Roti", qty_milli: 1000, unit_price: 20_000, status: "active" },
  { id: "x", product_name: "Batal", qty_milli: 1000, unit_price: 9_000, status: "removed" },
];

const payments: SalePayment[] = [
  { id: "p1", method_code: "cash", method_name: "Tunai", kind: "cash", amount: 33_000 },
  { id: "p2", method_code: "bca", method_name: "Transfer BCA", kind: "manual", amount: 22_000 },
];

const draft = (over: Partial<RefundDraft> = {}): RefundDraft => {
  const basis = refundBasis(order, lines, payments, []);
  const qty = { a: 1000 };
  const total = computeRefund(basis, qty).total;
  return {
    id: "r1",
    basis,
    qty,
    reason: "returned",
    note: "",
    restock: true,
    out: defaultRefundOut(total, payments),
    shift_id: "s1",
    created_at: "2026-12-09T05:00:00Z",
    ...over,
  };
};

describe("refund basis", () => {
  test("only active lines, with nets recomputed like at payment", () => {
    const b = refundBasis(order, lines, payments, []);
    expect(b.lines.map((l) => [l.id, l.net])).toEqual([
      ["a", 30_000],
      ["b", 20_000],
    ]);
  });

  test("a partial refund gives back the line's share with its tax", () => {
    const b = refundBasis(order, lines, payments, []);
    const r = computeRefund(b, { a: 1000 });
    expect(r.lines_amount).toBe(15_000);
    expect(r.tax).toBe(1_500);
    expect(r.total).toBe(16_500);
    expect(r.full).toBe(false);
  });

  test("the last refund takes exactly the rest of what was paid", () => {
    const first = buildRefund(draft(), () => "id");
    const b = refundBasis(order, lines, payments, [first.row]);
    expect(b.lines[0].refunded_milli).toBe(1000);
    const r = computeRefund(b, { a: 1000, b: 1000 });
    expect(r.full).toBe(true);
    expect(first.result.total + r.total).toBe(55_000);
  });
});

describe("where the money goes", () => {
  test("default: back to the original methods in proportion (CORE-24 rule 3)", () => {
    expect(defaultRefundOut(16_500, payments)).toEqual([
      { method_code: "cash", method_name: "Tunai", kind: "cash", amount: 9_900 },
      { method_code: "bca", method_name: "Transfer BCA", kind: "manual", amount: 6_600 },
    ]);
  });

  test("cash back needs the open shift (CORE-24 rule 6)", () => {
    expect(checkRefund(draft({ shift_id: null }))).toBe("no_shift");
    const noCash = draft({ shift_id: null });
    noCash.out = [{ method_code: "bca", method_name: "Transfer BCA", kind: "manual", amount: 16_500 }];
    expect(checkRefund(noCash)).toBeNull();
  });

  test("the money out must equal the refund, and other needs a note", () => {
    const d = draft();
    d.out = [{ ...d.out[0], amount: 1 }];
    expect(checkRefund(d)).toBe("payments_mismatch");
    expect(checkRefund(draft({ reason: "other" }))).toBe("note_required");
    expect(checkRefund(draft({ qty: { a: 3000 } }))).toBe("too_much");
    expect(checkRefund(draft({ qty: {} }))).toBe("nothing");
  });

  test("payload: decimal quantities, the claimed total and the payments out", () => {
    let n = 0;
    const { payload } = buildRefund(draft(), () => `n${++n}`);
    expect(payload.refund).toMatchObject({
      id: "r1",
      order_id: "o1",
      shift_id: "s1",
      reason_code: "returned",
      restock: true,
      total: 16_500,
    });
    expect(payload.lines).toEqual([{ id: "n1", order_line_id: "a", qty: 1, amount: 15_000 }]);
    expect(payload.payments.map((p) => [p.method_code, p.amount])).toEqual([
      ["cash", 9_900],
      ["bca", 6_600],
    ]);
  });
});

describe("refund of an order with two taxes and a fee (PAR-16)", () => {
  const charged: Row = {
    ...order,
    tax_total: 7_500,
    fee_total: 1_000,
    total: 58_500,
    paid_total: 58_500,
    ext: {
      service_order_types: [],
      taxes: [
        { name: "PPN", rate_bp: 1000 },
        { name: "Pajak daerah", rate_bp: 500 },
      ],
      fees: [{ name: "Kemasan", kind: "amount", value: 1000, order_types: [] }],
    },
  };
  const pay: SalePayment[] = [
    { id: "p1", method_code: "cash", method_name: "Tunai", kind: "cash", amount: 58_500 },
  ];

  test("one coffee back gives back its share of each tax and of the fee, like the server", () => {
    const basis = refundBasis(charged, lines, pay, []);
    expect(basis.tax_amounts).toEqual([5000, 2500]);
    expect(basis.fee_amounts).toEqual([1000]);
    const r = computeRefund(basis, { a: 1000 });
    // 15.000 of goods + tax 1.500 + 750 + fee 300.
    expect(r.tax_parts).toEqual([1500, 750]);
    expect(r.fee_parts).toEqual([300]);
    expect(r.total).toBe(17_550);
  });

  test("refunding everything in two steps gives back exactly what was paid", () => {
    const first = computeRefund(refundBasis(charged, lines, pay, []), { a: 1000 });
    expect(first.total).toBe(17_550);
    const prior: Row[] = [
      {
        id: "r0",
        total: first.total,
        tax_parts: first.tax_parts,
        fee_parts: first.fee_parts,
        tax: first.tax,
        lines: [{ order_line_id: "a", qty_milli: 1000, amount: 15_000 }],
      },
    ];
    const basis = refundBasis(charged, lines, pay, prior);
    const rest = computeRefund(basis, { a: 1000, b: 1000 });
    expect(first.total + rest.total).toBe(58_500);
  });
});

describe("refund of an order with a fee for flagged products only (PAR-16)", () => {
  // Kopi (flagged) 2 x 15.000 and Roti 20.000; a 5% fee only on the flagged line: 1.500. No tax.
  const flaggedLines: Row[] = [{ ...lines[0], fee_flag: true }, { ...lines[1] }];
  const charged: Row = {
    ...order,
    tax_rate_bp: 0,
    tax_total: 0,
    fee_total: 1_500,
    total: 51_500,
    paid_total: 51_500,
    ext: {
      service_order_types: [],
      fees: [{ name: "Kemasan", kind: "percent", value: 500, applies_to: "product_flag", order_types: [] }],
    },
  };
  const pay: SalePayment[] = [
    { id: "p1", method_code: "cash", method_name: "Tunai", kind: "cash", amount: 51_500 },
  ];

  test("the fee is spread over the flagged line only", () => {
    const basis = refundBasis(charged, flaggedLines, pay, []);
    expect(basis.fee_amounts).toEqual([1500]);
    expect(basis.fee_flag_only).toEqual([true]);
    // Refunding the unflagged roti gives back no fee; one kopi of two gives back half of it.
    expect(computeRefund(basis, { b: 1000 }).fee_total).toBe(0);
    expect(computeRefund(basis, { a: 1000 }).fee_parts).toEqual([750]);
    expect(computeRefund(basis, { a: 2000, b: 1000 }).total).toBe(51_500);
  });
});
