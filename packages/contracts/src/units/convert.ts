// Units and wholesale tiers (module retail.units, docs/specs/modules/retail-units.md). Integer maths only, twin of
// apps/api/internal/modules/units/convert.go; both pass test-vectors/stock-units/convert.json.
// Nothing here changes an order total: a line's unit price is an input of `computeOrder`, like any price.

/** Largest factor of a unit, in thousandths (100.000 base units): keeps quantity x factor inside safe integers. */
export const MAX_FACTOR_MILLI = 100_000_000;
/** One base unit, in thousandths. */
export const ONE_MILLI = 1000;

export interface PriceTier {
  /** The tier starts at this quantity, in thousandths of the unit. */
  min_qty_milli: number;
  price: number;
}

/** Quantity of a line in base units, in thousandths: round half up of qty x factor. Both are thousandths. */
export function baseQtyMilli(qtyMilli: number, factorMilli: number): number {
  return Math.floor((qtyMilli * factorMilli + 500) / 1000);
}

/** What the core's stock movement missed: base units less the quantity the core took (the quantity as sold). */
export function extraStockMilli(qtyMilli: number, factorMilli: number): number {
  return baseQtyMilli(qtyMilli, factorMilli) - qtyMilli;
}

/** The unit price for a quantity: the tier with the largest start not above it, else the unit's own price. */
export function tierPrice(unitPrice: number, tiers: readonly PriceTier[], qtyMilli: number): number {
  let best: PriceTier | undefined;
  for (const t of tiers) {
    if (t.min_qty_milli <= qtyMilli && (!best || t.min_qty_milli > best.min_qty_milli)) best = t;
  }
  return best ? best.price : unitPrice;
}
