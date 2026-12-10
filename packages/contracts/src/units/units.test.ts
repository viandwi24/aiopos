import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { baseQtyMilli, extraStockMilli, type PriceTier, tierPrice } from "./convert";

const dir = join(import.meta.dir, "../../test-vectors/stock-units");
const v = JSON.parse(readFileSync(join(dir, "convert.json"), "utf8")) as {
  base_qty: { name: string; qty_milli: number; factor_milli: number; expected: number }[];
  extra: { name: string; qty_milli: number; factor_milli: number; expected: number }[];
  tier_price: { name: string; unit_price: number; tiers: PriceTier[]; qty_milli: number; expected: number }[];
};

test("convert.json: base quantity, stock extra and tier price (same file as the Go twin)", () => {
  for (const c of v.base_qty) expect(baseQtyMilli(c.qty_milli, c.factor_milli), c.name).toBe(c.expected);
  for (const c of v.extra) expect(extraStockMilli(c.qty_milli, c.factor_milli), c.name).toBe(c.expected);
  for (const c of v.tier_price)
    expect(tierPrice(c.unit_price, c.tiers, c.qty_milli), c.name).toBe(c.expected);
});
