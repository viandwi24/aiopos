import { expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { earnPoints, redeemCap, redeemedPoints, redeemReason, tierFor } from "./points";
import { evaluatePromos, type PromoCart, type PromoRule } from "./promo";

const dir = join(import.meta.dir, "../../test-vectors/loyalty");
const read = <T>(name: string): T => JSON.parse(readFileSync(join(dir, name), "utf8")) as T;

test("points.json: earn, redeem cap and tier (same file as the Go twin)", () => {
  const v = read<{
    earn: {
      name: string;
      total: number;
      rules: { earn_amount: number; earn_points: number };
      multiplier_bp: number;
      expected: number;
    }[];
    redeem_max: {
      name: string;
      balance: number;
      subtotal: number;
      rules: { redeem_value: number; redeem_min_points: number; redeem_max_bp: number };
      expected: number;
    }[];
    tiers: {
      name: string;
      tiers: { name: string; min_points: number; earn_multiplier_bp: number }[];
      lifetime: number;
      expected: string | null;
    }[];
  }>("points.json");
  for (const c of v.earn) expect(earnPoints(c.total, c.rules, c.multiplier_bp), c.name).toBe(c.expected);
  for (const c of v.redeem_max) expect(redeemCap(c.balance, c.subtotal, c.rules), c.name).toBe(c.expected);
  for (const c of v.tiers) expect(tierFor(c.tiers, c.lifetime)?.name ?? null, c.name).toBe(c.expected);
});

test("promo.json: which discount a cart is offered", () => {
  const v = read<{
    base_promo: PromoRule;
    base_cart: PromoCart;
    cases: { name: string; promos: Partial<PromoRule>[]; cart: Partial<PromoCart>; expected: unknown[] }[];
  }>("promo.json");
  for (const c of v.cases) {
    const promos = c.promos.map((p) => ({ ...v.base_promo, ...p }));
    const got = evaluatePromos(promos, { ...v.base_cart, ...c.cart }).map((o) => ({
      promo_id: o.promo_id,
      amount: o.amount,
      discounts: o.discounts,
    }));
    expect(got, c.name).toEqual(c.expected as never);
  }
});

test("a redeem reason round-trips and nothing else parses", () => {
  expect(redeemedPoints(redeemReason(120))).toBe(120);
  expect(redeemedPoints("modul:poin:0")).toBeNull();
  expect(redeemedPoints("modul:promo:abc")).toBeNull();
  expect(redeemedPoints("diskon teman")).toBeNull();
  expect(redeemedPoints(null)).toBeNull();
});
