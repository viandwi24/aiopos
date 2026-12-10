// Scheduled promos (module loyalty.promo). The evaluator only decides WHICH ordinary discount to offer for a
// cart; the discount itself is applied and priced by the core (computeOrder / money.Compute). The cashier
// evaluates on the device (offline); the server re-evaluates every "modul:promo:" discount with the Go twin
// (apps/api/internal/modules/loyalty/promo_eval.go), held to the same vectors (test-vectors/loyalty/promo.json),
// and treats one that does not match as an ordinary discount (docs/specs/modules/loyalty-promo.md).
// Local date, weekday and minute come from the caller, converted with the business time zone, so this stays pure.

export interface PromoRule {
  id: string;
  name: string;
  active: boolean;
  /** Local dates YYYY-MM-DD, both inclusive; null = no limit. */
  starts_on: string | null;
  ends_on: string | null;
  /** Bit 0 = Monday ... bit 6 = Sunday. */
  days_mask: number;
  /** Minutes after local midnight, [start, end); both null = all day. */
  start_minute: number | null;
  end_minute: number | null;
  min_subtotal: number;
  members_only: boolean;
  scope: "order" | "items";
  /** `items` only: null/null = every line. */
  category_id: string | null;
  product_id: string | null;
  reward_kind: "percent" | "amount";
  /** percent: basis points; amount: rupiah. */
  reward_value: number;
}

export interface PromoCartLine {
  id: string;
  product_id: string;
  category_id: string | null;
  /** Line gross, before any discount. */
  gross: number;
  /** A line that has a discount already is left alone. */
  discounted?: boolean;
}

export interface PromoCart {
  /** Business-local date YYYY-MM-DD, weekday 0 = Monday ... 6 = Sunday, minute 0..1439. */
  local_date: string;
  weekday: number;
  minute: number;
  has_customer: boolean;
  /** Subtotal after line discounts (what an order discount is measured against). */
  subtotal: number;
  lines: PromoCartLine[];
}

export interface PromoDiscount {
  /** Absent: the whole order. */
  line?: string;
  kind: "percent" | "amount";
  value: number;
  /** What it takes off, for ranking and the label. */
  amount: number;
}

export interface PromoOffer {
  promo_id: string;
  name: string;
  discounts: PromoDiscount[];
  /** Sum of the discount amounts. */
  amount: number;
}

/** Percent rounds half up, like the core. */
function reward(kind: "percent" | "amount", value: number, base: number): PromoDiscount | null {
  if (base <= 0) return null;
  if (kind === "percent") {
    const amount = Math.floor((base * value + 5000) / 10_000);
    return amount > 0 ? { kind, value, amount } : null;
  }
  const v = Math.min(value, base);
  return v > 0 ? { kind, value: v, amount: v } : null;
}

function schedules(p: PromoRule, c: PromoCart): boolean {
  if (!p.active) return false;
  if (p.starts_on && c.local_date < p.starts_on) return false;
  if (p.ends_on && c.local_date > p.ends_on) return false;
  if ((p.days_mask & (1 << c.weekday)) === 0) return false;
  if (
    p.start_minute !== null &&
    p.end_minute !== null &&
    (c.minute < p.start_minute || c.minute >= p.end_minute)
  )
    return false;
  return true;
}

/** Offers that apply to the cart, best first (largest amount, then the smaller id). */
export function evaluatePromos(promos: readonly PromoRule[], cart: PromoCart): PromoOffer[] {
  const offers: PromoOffer[] = [];
  for (const p of promos) {
    if (!schedules(p, cart)) continue;
    if (p.members_only && !cart.has_customer) continue;
    if (cart.subtotal < p.min_subtotal) continue;
    const discounts: PromoDiscount[] = [];
    if (p.scope === "order") {
      const d = reward(p.reward_kind, p.reward_value, cart.subtotal);
      if (d) discounts.push(d);
    } else {
      for (const l of cart.lines) {
        if (l.discounted) continue;
        if (p.product_id && l.product_id !== p.product_id) continue;
        if (p.category_id && l.category_id !== p.category_id) continue;
        const d = reward(p.reward_kind, p.reward_value, l.gross);
        if (d) discounts.push({ ...d, line: l.id });
      }
    }
    if (discounts.length === 0) continue;
    offers.push({
      promo_id: p.id,
      name: p.name,
      discounts,
      amount: discounts.reduce((s, d) => s + d.amount, 0),
    });
  }
  return offers.sort(
    (a, b) => b.amount - a.amount || (a.promo_id < b.promo_id ? -1 : a.promo_id > b.promo_id ? 1 : 0),
  );
}
