// Where a module may name the unit price of a cart line from what the line is (its unit, its quantity), next to the
// variant-level `price-hooks.ts`. A line's `unit_price` is already an input of `computeOrder`, so a module that knows
// another price (a wholesale tier by quantity, retail.units) only picks the number that goes in; the core's money
// does not change. The module registers a function when its code loads; a hook that returns null (or throws) leaves
// the line's own price. With no module on nothing is registered and every line keeps its price.

import type { CartLine } from "./types";

export interface LinePriceContext {
  cartId: string;
}

export type LinePriceHook = (line: CartLine, ctx: LinePriceContext) => number | null;

const hooks = new Set<LinePriceHook>();

/** Registers a line price hook. Returns the way to unregister. */
export function registerLinePriceHook(hook: LinePriceHook): () => void {
  hooks.add(hook);
  return () => hooks.delete(hook);
}

/** The first module price for a line as it stands now (its quantity included); null when none applies. */
export function resolveLinePrice(line: CartLine, ctx: LinePriceContext): number | null {
  for (const hook of hooks) {
    try {
      const price = hook(line, ctx);
      if (price !== null && Number.isSafeInteger(price) && price >= 0) return price;
    } catch {
      // a module must never stop a sale
    }
  }
  return null;
}
