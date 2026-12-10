// Where a module may name the unit price of a line when it is added to the cart (module-system.md section 3.3
// family). The core's money does not change: a line's `unit_price` is already an input of `computeOrder`, so a
// module that knows another price (the online channel's price list, MOD-06) only picks the number that goes in.
// The core never reads a module's data; the module registers a function when its code loads and the engine asks
// it for each line it adds or re-prices. A hook that returns null (or throws) leaves the catalog price.

export type PriceHook = (cartId: string, variantId: string) => number | null;

const hooks = new Set<PriceHook>();

/** Registers a price hook. Returns the way to unregister. */
export function registerPriceHook(hook: PriceHook): () => void {
  hooks.add(hook);
  return () => hooks.delete(hook);
}

/** The first module price for a variant on a cart; null when no module has one (the catalog price applies). */
export function hookedPrice(cartId: string, variantId: string): number | null {
  for (const hook of hooks) {
    try {
      const price = hook(cartId, variantId);
      if (price !== null && Number.isSafeInteger(price) && price >= 0) return price;
    } catch {
      // a module must never stop a sale
    }
  }
  return null;
}
