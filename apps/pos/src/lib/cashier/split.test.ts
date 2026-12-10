import { describe, expect, test } from "bun:test";
import { totals } from "./cart";
import { emptyCart, line } from "./fixtures";
import {
  assign,
  equalParts,
  openSplit,
  previewSplit,
  splitPayload,
  startAssignment,
  toParts,
  unitsOf,
} from "./split";
import type { Cart } from "./types";

const TAXED = {
  tax_rate_bp: 1000,
  tax_inclusive: false,
  tax_includes_service: false,
  service_charge_bp: 500,
  service_order_types: ["dine_in" as const],
  rounding_mode: "nearest" as const,
  rounding_unit: 100,
};

const cart = (): Cart => ({
  ...emptyCart(TAXED),
  lines: [line(1, 18_000, 3000), line(2, 12_500, 1000), line(3, 40_000, 1250)],
});

describe("split per item", () => {
  test("whole units can be cut, a weighed line moves whole", () => {
    const [a, b, c] = cart().lines;
    expect(unitsOf(a)).toBe(3);
    expect(unitsOf(b)).toBe(1);
    expect(unitsOf(c)).toBe(1);
  });

  test("the children's totals add up to the parent's total exactly", () => {
    const c = cart();
    let a = startAssignment(c);
    a = assign(a, c.lines[0].id, 2, 1);
    a = assign(a, c.lines[2].id, 0, 2);
    const p = previewSplit(c, a, 3);
    expect(p.problem).toBe("");
    expect(p.children.reduce((s, ch) => s + ch.result.total, 0)).toBe(totals(c).total);
    expect(toParts(c, a, 3).map((x) => x.lines.map((l) => l.qty_milli))).toEqual([
      [2000, 1000],
      [1000],
      [1250],
    ]);
  });

  test("a part with nothing in it is refused", () => {
    const c = cart();
    expect(previewSplit(c, startAssignment(c), 2).problem).toBe("empty_part");
  });

  test("a bill with part payments cannot be split per item (CORE-15 rule 5)", () => {
    const c = cart();
    const paid: Cart = {
      ...c,
      open: {
        label: "M1",
        base_label: "M1",
        base: {},
        paid_total: 1,
        rounding_adjust: 0,
        payments: [],
        parent_order_id: null,
      },
    };
    expect(previewSplit(paid, startAssignment(c), 2).problem).toBe("paid");
  });

  test("the payload names the source lines and quantities as text", () => {
    const c = cart();
    const a = assign(startAssignment(c), c.lines[1].id, 0, 1);
    let n = 0;
    const p = splitPayload(c, a, 2, ["c1", "c2"], ["N1", "N2"], () => `l${++n}`, "t");
    expect(p.order_id).toBe(c.id);
    expect(p.children[1]).toEqual({
      id: "c2",
      number: "N2",
      created_at: "t",
      lines: [{ id: "l3", source_line_id: c.lines[1].id, qty: "1" }],
    });
    expect(p.children[0].lines.map((l) => l.qty)).toEqual(["3", "1.25"]);
  });
});

describe("split with fees (PAR-16)", () => {
  const withFee = (fee: NonNullable<Cart["pricing"]["fees"]>[number]): Cart => {
    const c = cart();
    return { ...c, pricing: { ...c.pricing, fees: [fee] } };
  };
  const assigned = (c: Cart) => assign(startAssignment(c), c.lines[1].id, 0, 1);

  test("a fixed fee blocks the per-item split, as the server does", () => {
    const c = withFee({ name: "Kemasan", kind: "amount", value: 1000 });
    expect(previewSplit(c, assigned(c), 2)).toEqual({ problem: "fixed_fee", children: [] });
  });

  test("a percent fee still splits and the children add up", () => {
    const c = withFee({ name: "Layanan tambahan", kind: "percent", value: 300 });
    const p = previewSplit(c, assigned(c), 2);
    expect(p.problem).toBe("");
    expect(p.children.reduce((sum, ch) => sum + ch.result.total, 0)).toBe(totals(c).total);
  });
});

describe("split equally", () => {
  test("Rp100.000 in 3 parts is 33.333, 33.333, 33.334 (CORE-15)", () => {
    expect(equalParts(100_000, 3)).toEqual([33_333, 33_333, 33_334]);
  });

  test("fewer than 2 or more than 20 parts is not a split", () => {
    expect(equalParts(100_000, 1)).toEqual([]);
    expect(equalParts(100_000, 21)).toEqual([]);
  });
});

describe("split dialog start", () => {
  test("a fresh bill starts per item, a part-paid bill starts equal on what is left", () => {
    const fresh = cart();
    expect(openSplit(fresh).mode).toBe("items");
    const paid = totals(fresh).total;
    const partPaid: Cart = {
      ...fresh,
      open: { paid_total: 20_000 } as unknown as Cart["open"],
    };
    const s = openSplit(partPaid);
    expect(s.mode).toBe("equal");
    expect(s.paidParts).toBe(0);
    expect(s.equalBase).toBeLessThanOrEqual(paid);
  });
});
