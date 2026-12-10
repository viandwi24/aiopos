// What the cashier decides from the local loyalty data, offline: the tier and balance of the customer, the promo
// offered for the cart, the points that may be redeemed. Pure; the maths is in @pos/contracts (shared vectors).
import {
  evaluatePromos,
  type LoyaltyRules,
  type LoyaltyTier,
  type PromoCart,
  type PromoOffer,
  type PromoRule,
  promoReason,
  redeemCap,
  redeemedPoints,
  tierFor,
} from "@pos/contracts";
import type { Mutation } from "@pos/sync";
import { activeLines, totals } from "../../cashier/cart";
import type { Cart } from "../../cashier/types";
import {
  type BalanceRow,
  DEFAULT_RULES,
  type ProgramRow,
  REDEEM_MUTATION,
  REWARD_PREFIX,
  type RewardRow,
} from "./rows";

const WEEKDAYS: Record<string, number> = { Mon: 0, Tue: 1, Wed: 2, Thu: 3, Fri: 4, Sat: 5, Sun: 6 };

/** Business-local date (YYYY-MM-DD), weekday (0 = Monday) and minute of the day for `now` in an IANA zone. */
export function localParts(
  now: Date,
  timeZone: string,
): { local_date: string; weekday: number; minute: number } {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    weekday: "short",
    hourCycle: "h23",
  }).formatToParts(now);
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? "";
  return {
    local_date: `${get("year")}-${get("month")}-${get("day")}`,
    weekday: WEEKDAYS[get("weekday")] ?? 0,
    minute: Number(get("hour")) * 60 + Number(get("minute")),
  };
}

export function rulesOf(program: ProgramRow | undefined): LoyaltyRules {
  return program?.rules ?? DEFAULT_RULES;
}

export function tierOf(
  program: ProgramRow | undefined,
  lifetime: number,
): (LoyaltyTier & { id: string }) | null {
  return program ? tierFor(program.tiers, lifetime) : null;
}

/** Points the customer can still spend here: the pulled balance minus redemptions waiting in the outbox. */
export function availablePoints(
  balance: BalanceRow | undefined,
  customerId: string,
  pending: ReadonlyArray<Mutation>,
  rewards: ReadonlyArray<RewardRow> = [],
): number {
  if (balance && !balance.active) return 0;
  let points = balance?.points ?? 0;
  for (const m of pending) {
    if (m.type === REDEEM_MUTATION) {
      const p = m.payload as { customer_id?: unknown; points?: unknown };
      if (p.customer_id === customerId && typeof p.points === "number") points -= p.points;
    } else if (m.type === "order.complete") {
      points -= pendingRewardPoints(m.payload, customerId, rewards);
    }
  }
  return Math.max(points, 0);
}

/** Points a queued sale will spend on reward lines (the server takes them with the sale, there is no own mutation). */
export function pendingRewardPoints(
  payload: unknown,
  customerId: string,
  rewards: ReadonlyArray<RewardRow>,
): number {
  const p = payload as {
    order?: { customer_id?: unknown };
    lines?: { id?: unknown; qty?: unknown }[];
    discounts?: { order_line_id?: unknown; reason?: unknown }[];
  };
  if (p?.order?.customer_id !== customerId || !Array.isArray(p.discounts)) return 0;
  let total = 0;
  for (const d of p.discounts) {
    const reason = typeof d.reason === "string" ? d.reason : "";
    if (!reason.startsWith(REWARD_PREFIX) || !d.order_line_id) continue;
    const reward = rewards.find((r) => r.id === reason.slice(REWARD_PREFIX.length));
    const line = p.lines?.find((l) => l.id === d.order_line_id);
    const qty = Math.max(1, Math.round(Number(line?.qty ?? 1)));
    if (reward) total += reward.points_cost * qty;
  }
  return total;
}

/** Points the cart on screen already spends on reward lines. */
export function cartRewardPoints(cart: Cart, rewards: ReadonlyArray<RewardRow>): number {
  let total = 0;
  for (const l of activeLines(cart)) {
    const reason = l.discount?.reason ?? "";
    if (!reason.startsWith(REWARD_PREFIX)) continue;
    const reward = rewards.find((r) => r.id === reason.slice(REWARD_PREFIX.length));
    if (reward) total += reward.points_cost * Math.max(1, Math.round(l.qty_milli / 1000));
  }
  return total;
}

/** The cart as the promo evaluator reads it. */
export function promoCartOf(cart: Cart, now: Date, timeZone: string): PromoCart {
  const t = totals(cart);
  return {
    ...localParts(now, timeZone),
    has_customer: Boolean(cart.customer),
    subtotal: t.subtotal,
    lines: activeLines(cart).map((l, i) => ({
      id: l.id,
      product_id: l.product_id,
      category_id: l.category_id,
      gross: t.lines[i]?.gross ?? 0,
      discounted: Boolean(l.discount),
    })),
  };
}

/** The one promo offered for the cart: the best of those that apply. An order discount already there hides order promos. */
export function bestOffer(
  promos: ReadonlyArray<PromoRule>,
  cart: Cart,
  now: Date,
  timeZone: string,
): PromoOffer | null {
  const usable = cart.discount ? promos.filter((p) => p.scope !== "order") : promos;
  if (usable.length === 0 || activeLines(cart).length === 0) return null;
  return evaluatePromos(usable, promoCartOf(cart, now, timeZone))[0] ?? null;
}

const PROMO_PREFIX = promoReason("");

/** Ids of the promos whose discount is on the cart now (reason `modul:promo:<id>`). */
export function appliedPromoIds(cart: Cart): string[] {
  const ids = new Set<string>();
  for (const d of [
    cart.discount,
    ...cart.lines.filter((l) => l.status === "active").map((l) => l.discount),
  ]) {
    const reason = d?.reason ?? "";
    if (reason.startsWith(PROMO_PREFIX)) ids.add(reason.slice(PROMO_PREFIX.length));
  }
  return [...ids];
}

/** Points on the cart as an order discount, or null. */
export function cartRedeem(cart: Cart): number | null {
  return redeemedPoints(cart.discount?.reason);
}

/** The most points the customer may redeem on this cart (0 = not possible now). */
export function redeemLimit(cart: Cart, available: number, rules: LoyaltyRules): number {
  return redeemCap(available, totals(cart).subtotal, rules);
}

/** `loyalty.redeem` for a cart that pays with points, to be written right after `order.complete`. */
export function redeemMutation(cart: Cart): { type: "loyalty.redeem"; payload: Record<string, unknown> }[] {
  const points = cartRedeem(cart);
  if (!points || !cart.customer) return [];
  return [{ type: REDEEM_MUTATION, payload: { order_id: cart.id, customer_id: cart.customer.id, points } }];
}

/**
 * True when the cart already holds an active line of the variant. The cashier's add merges into such a line, which
 * would make the paid units free, so a reward is not offered then (it must be its own line of one unit).
 */
export function variantInCart(cart: Cart, variantId: string): boolean {
  return activeLines(cart).some((l) => l.variant_id === variantId);
}
