import { describe, expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { computeOrder, type OrderInput, type OrderResult } from "./money";
import { checkSplit, type SplitPart, splitEqual, splitItems } from "./split";

const dir = join(import.meta.dir, "../../test-vectors/money");
type SplitVector = {
  id: string;
  input: OrderInput;
  split_items?: { parts: SplitPart[]; children: { rounding_adjust: number; expected: OrderResult }[] };
  split_equal?: { total: number; n: number; parts: number[] }[];
  split_checks?: { parts: SplitPart[]; code: string }[];
};
const vectors = readdirSync(dir)
  .filter((f) => f.endsWith(".json"))
  .map((f) => JSON.parse(readFileSync(join(dir, f), "utf8")) as SplitVector)
  .filter((v) => v.split_items || v.split_equal || v.split_checks);

describe("split vectors", () => {
  test("exist", () => {
    expect(vectors.length).toBeGreaterThanOrEqual(2);
  });
  for (const v of vectors) {
    test(v.id, () => {
      const s = v.split_items;
      if (s) {
        expect(checkSplit(v.input, s.parts)).toBe("");
        const children = splitItems(v.input, s.parts);
        expect(children.length).toBe(s.children.length);
        children.forEach((c, i) => {
          expect(c.input.rounding_adjust ?? 0).toBe(s.children[i].rounding_adjust);
          expect(c.result).toEqual(s.children[i].expected);
          expect(computeOrder(c.input)).toEqual(c.result);
        });
        expect(children.reduce((sum, c) => sum + c.result.total, 0)).toBe(computeOrder(v.input).total);
      }
      for (const e of v.split_equal ?? []) expect(splitEqual(e.total, e.n)).toEqual(e.parts);
      for (const c of v.split_checks ?? []) expect(checkSplit(v.input, c.parts)).toBe(c.code as never);
    });
  }
});

describe("splitEqual", () => {
  test("always adds up, remainder to the last part", () => {
    for (let total = 0; total < 500; total += 7) {
      for (let n = 1; n <= 12; n++) {
        const parts = splitEqual(total, n);
        expect(parts.reduce((s, p) => s + p, 0)).toBe(total);
        for (let i = 0; i < n - 1; i++) expect(parts[i]).toBe(Math.floor(total / n));
      }
    }
    expect(splitEqual(100, 0)).toEqual([]);
  });
});

test("rounding_adjust never takes the total below zero", () => {
  const r = computeOrder({ lines: [{ unit_price: 500, qty_milli: 1000 }], rounding_adjust: -900 });
  expect(r.total).toBe(0);
  expect(r.rounding).toBe(-500);
});

test("splitItems always adds up and never goes below zero (ADR 0022)", () => {
  const prices = [100, 300, 400, 950, 1250, 18000, 22500];
  for (const mode of ["none", "down", "up", "nearest"] as const) {
    for (const unit of [100, 500, 1000]) {
      for (let n = 2; n <= 6; n++) {
        for (let start = 0; start < prices.length; start++) {
          const input: OrderInput = {
            lines: Array.from({ length: n }, (_, i) => ({
              unit_price: prices[(start + i) % prices.length],
              qty_milli: 1000,
            })),
            rounding_mode: mode,
            rounding_unit: unit,
            tax_rate_bp: 1100,
            service_applies: true,
            service_charge_bp: 500,
          };
          const parts = input.lines.map((_, i) => ({ lines: [{ line: i, qty_milli: 1000 }] }));
          const children = splitItems(input, parts);
          for (const c of children) expect(c.result.total).toBeGreaterThanOrEqual(0);
          expect(children.reduce((s, c) => s + c.result.total, 0)).toBe(computeOrder(input).total);
        }
      }
    }
  }
});
