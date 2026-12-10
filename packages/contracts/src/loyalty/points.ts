// Loyalty points (module loyalty.promo, docs/specs/modules/loyalty-promo.md). Integer maths only, twin of
// apps/api/internal/modules/loyalty/points.go; both pass test-vectors/loyalty/points.json.
// Nothing here changes an order total: points reach an order only as an ordinary order discount.

/** Caps that keep every product below Number.MAX_SAFE_INTEGER; the Go twin uses the same numbers. */
export const MAX_POINTS = 1_000_000_000;
const BP = 10_000;

export interface LoyaltyRules {
  /** Rupiah that earn `earn_points`. */
  earn_amount: number;
  earn_points: number;
  /** Rupiah one point is worth when redeemed. */
  redeem_value: number;
  redeem_min_points: number;
  /** Most of the subtotal points may pay, basis points. */
  redeem_max_bp: number;
}

/** Used until the owner saves settings: Rp10.000 = 1 poin, 1 poin = Rp100, at most 50%. */
export const DEFAULT_RULES: LoyaltyRules = {
  earn_amount: 10_000,
  earn_points: 1,
  redeem_value: 100,
  redeem_min_points: 1,
  redeem_max_bp: 5000,
};

export interface LoyaltyTier {
  name: string;
  min_points: number;
  /** 10000 = x1. */
  earn_multiplier_bp: number;
}

/** floor(total / earn_amount) * earn_points, times the tier multiplier, floored. */
export function earnPoints(
  total: number,
  rules: Pick<LoyaltyRules, "earn_amount" | "earn_points">,
  multiplierBp = BP,
): number {
  if (total <= 0 || rules.earn_amount < 1 || rules.earn_points < 1) return 0;
  const mult = Math.max(multiplierBp, BP);
  const q = Math.min(Math.floor(total / rules.earn_amount), MAX_POINTS);
  const base = Math.min(q * rules.earn_points, MAX_POINTS);
  return Math.min(Math.floor((base * mult) / BP), MAX_POINTS);
}

/** Most points that may be redeemed on a cart: the balance and the allowed share of the subtotal, whole points. */
export function redeemCap(
  balance: number,
  subtotal: number,
  rules: Pick<LoyaltyRules, "redeem_value" | "redeem_min_points" | "redeem_max_bp">,
): number {
  if (balance <= 0 || subtotal <= 0 || rules.redeem_value < 1) return 0;
  const byShare = Math.floor(Math.floor((subtotal * rules.redeem_max_bp) / BP) / rules.redeem_value);
  const n = Math.min(balance, byShare);
  return n < rules.redeem_min_points ? 0 : n;
}

/** The tier with the highest `min_points` not above `lifetime`, or null. */
export function tierFor<T extends Pick<LoyaltyTier, "min_points">>(
  tiers: readonly T[],
  lifetime: number,
): T | null {
  let found: T | null = null;
  for (const t of tiers)
    if (t.min_points <= lifetime && (found === null || t.min_points > found.min_points)) found = t;
  return found;
}

/** Marker of a discount made by this module: `modul:poin:<points>` or `modul:promo:<promo id>`. */
export const MODULE_DISCOUNT_PREFIX = "modul:";
export const redeemReason = (points: number): string => `${MODULE_DISCOUNT_PREFIX}poin:${points}`;
export const promoReason = (promoId: string): string => `${MODULE_DISCOUNT_PREFIX}promo:${promoId}`;

/** Points of a `modul:poin:<n>` reason, or null for any other reason. */
export function redeemedPoints(reason: string | null | undefined): number | null {
  const m = /^modul:poin:(\d{1,10})$/.exec(reason ?? "");
  if (!m) return null;
  const n = Number(m[1]);
  return Number.isSafeInteger(n) && n > 0 ? n : null;
}
