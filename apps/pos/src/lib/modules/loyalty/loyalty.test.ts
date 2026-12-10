import { describe, expect, test } from "bun:test";
import type { Mutation } from "@pos/sync";
import { saleMutations } from "../../cashier/sale-hooks";
import { availablePoints, localParts, redeemMutation, variantInCart } from "./logic";
import { readBalance, readProgram, readPromo } from "./rows";
import "./hook";

const mut = (type: string, payload: unknown) => ({ type, payload }) as unknown as Mutation;

describe("loyalty rows", () => {
  test("a program reads rules and tiers", () => {
    const p = readProgram("p", {
      earn_amount: 10000,
      earn_points: 1,
      redeem_value: 100,
      redeem_min_points: 1,
      redeem_max_bp: 5000,
      tiers: [{ id: "t", name: "Emas", min_points: 100, earn_multiplier_bp: 12500 }, { bad: 1 }],
    });
    expect(p?.rules.redeem_value).toBe(100);
    expect(p?.tiers).toHaveLength(1);
  });
  test("malformed rows are refused", () => {
    expect(readProgram("p", { earn_amount: 1.5 })).toBeNull();
    expect(readPromo("x", { name: "a" })).toBeNull();
    expect(readBalance("c", { points: "1" })).toBeNull();
    expect(readBalance("c", { points: 5, lifetime_points: 9 })?.points).toBe(5);
  });
});

describe("loyalty offline balance", () => {
  test("redemptions waiting in the outbox come off the balance, never below zero", () => {
    const bal = { id: "c", points: 100, lifetime_points: 100, active: true };
    const pending = [
      mut("loyalty.redeem", { customer_id: "c", points: 30 }),
      mut("loyalty.redeem", { customer_id: "other", points: 50 }),
      mut("order.complete", {}),
    ];
    expect(availablePoints(bal, "c", pending)).toBe(70);
    expect(availablePoints(bal, "c", [mut("loyalty.redeem", { customer_id: "c", points: 500 })])).toBe(0);
    expect(availablePoints(undefined, "c", [])).toBe(0);
  });
});

describe("local time parts", () => {
  test("Monday 2026-12-07 18:30 UTC is Tuesday 01:30 in Jakarta", () => {
    expect(localParts(new Date("2026-12-07T18:30:00Z"), "Asia/Jakarta")).toEqual({
      local_date: "2026-12-08",
      weekday: 1,
      minute: 90,
    });
  });
});

describe("sale hook", () => {
  test("a cart paying with points queues one redeem; others queue nothing", () => {
    const base = { id: "o1", customer: { id: "c1" }, lines: [] } as never;
    const withPoints = { ...(base as object), discount: { reason: "modul:poin:25" } } as never;
    expect(redeemMutation(withPoints)).toEqual([
      { type: "loyalty.redeem", payload: { order_id: "o1", customer_id: "c1", points: 25 } },
    ]);
    expect(redeemMutation(base)).toEqual([]);
    expect(saleMutations(withPoints)).toHaveLength(1);
  });
});

describe("reward items", () => {
  const rewards = [{ id: "rw", name: "Kopi gratis", variant_id: "v", product_id: "p", points_cost: 50 }];
  const sale = (customer: string, reason: string, qty: number) =>
    mut("order.complete", {
      order: { customer_id: customer },
      lines: [{ id: "l1", qty }],
      discounts: [{ order_line_id: "l1", reason }],
    });
  test("a program and a balance read the new fields", () => {
    const p = readProgram("p", {
      earn_amount: 10000,
      earn_points: 1,
      redeem_value: 100,
      redeem_min_points: 1,
      redeem_max_bp: 5000,
      tiers: [],
      rewards: [rewards[0], { id: "bad" }],
    });
    expect(p?.rewards).toHaveLength(1);
    expect(readBalance("c", { points: 5, lifetime_points: 9 })?.active).toBe(true);
    expect(readBalance("c", { points: 5, lifetime_points: 9, active: false })?.active).toBe(false);
  });
  test("queued sales spend reward points until they are pulled back as a balance", () => {
    const bal = { id: "c", points: 120, lifetime_points: 0, active: true };
    expect(availablePoints(bal, "c", [sale("c", "modul:hadiah:rw", 2)], rewards)).toBe(20);
    expect(availablePoints(bal, "c", [sale("other", "modul:hadiah:rw", 1)], rewards)).toBe(120);
    expect(availablePoints(bal, "c", [sale("c", "modul:diskon:rw", 1)], rewards)).toBe(120);
  });
  test("a member that is switched off has nothing to spend", () => {
    expect(availablePoints({ id: "c", points: 500, lifetime_points: 0, active: false }, "c", [])).toBe(0);
  });
});

describe("reward lines are never merged into paid ones", () => {
  test("a reward is blocked while the variant is already in the cart", () => {
    const line = (variant: string, status: string) => ({ id: variant + status, variant_id: variant, status });
    const cart = { lines: [line("kopi", "active"), line("teh", "voided")] } as never;
    expect(variantInCart(cart, "kopi")).toBe(true);
    expect(variantInCart(cart, "teh")).toBe(false);
    expect(variantInCart(cart, "roti")).toBe(false);
  });
});
