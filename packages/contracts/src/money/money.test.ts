import { describe, expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import {
  allocate,
  computeOrder,
  type Discount,
  discountBp,
  discountWithinLimit,
  type OrderInput,
  type OrderResult,
  type Settlement,
  serviceApplies,
  settlePayments,
  type Tender,
} from "./money";

const dir = join(import.meta.dir, "../../test-vectors/money");
const vectors = readdirSync(dir)
  .filter((f) => f.endsWith(".json"))
  .map(
    (f) =>
      JSON.parse(readFileSync(join(dir, f), "utf8")) as {
        id: string;
        input: OrderInput;
        expected: OrderResult;
        settlement?: { tenders: Tender[]; expected: Settlement };
        discount_checks?: {
          discount: Discount;
          base: number;
          limit_bp: number;
          bp: number;
          within: boolean;
        }[];
      },
  );

describe("money test vectors", () => {
  test("vectors exist", () => {
    expect(vectors.length).toBeGreaterThanOrEqual(5);
  });
  for (const v of vectors) {
    test(v.id, () => {
      const got = computeOrder(v.input);
      expect(got).toEqual(v.expected);
      if (v.settlement) {
        expect(settlePayments(got.total, v.settlement.tenders)).toEqual(v.settlement.expected);
      }
      for (const c of v.discount_checks ?? []) {
        expect(discountWithinLimit(c.discount, c.base, c.limit_bp)).toBe(c.within);
        expect(discountBp(c.discount, c.base)).toBe(c.bp);
      }
    });
  }
});

describe("allocate", () => {
  test("ties go to the earlier line", () => {
    expect(allocate(100n, [1000n, 1000n, 1000n])).toEqual([34n, 33n, 33n]);
  });
  test("zero weights allocate nothing", () => {
    expect(allocate(100n, [0n, 0n])).toEqual([0n, 0n]);
  });
  test("always sums to total", () => {
    const parts = allocate(997n, [3n, 7n, 11n, 13n]);
    expect(parts.reduce((s, p) => s + p, 0n)).toBe(997n);
  });
});

describe("serviceApplies", () => {
  test("only a typed order of a charged type", () => {
    expect(serviceApplies("dine_in", ["dine_in"])).toBe(true);
    expect(serviceApplies("takeaway", ["dine_in"])).toBe(false);
    expect(serviceApplies(null, ["dine_in"])).toBe(false);
    expect(serviceApplies("dine_in", [])).toBe(false);
  });
});

describe("settlePayments", () => {
  test("cash only: the rest is change", () => {
    const s = settlePayments(47500, [{ kind: "cash", tendered: 100000 }]);
    expect(s.payments[0]).toEqual({ amount: 47500, change_due: 52500 });
    expect(s.remaining).toBe(0);
  });
  test("short and over", () => {
    expect(settlePayments(47500, [{ kind: "other", tendered: 20000 }]).remaining).toBe(27500);
    const over = settlePayments(47500, [{ kind: "other", tendered: 50000 }]);
    expect(over.excess).toBe(2500);
    expect(over.change_total).toBe(0);
  });
});
