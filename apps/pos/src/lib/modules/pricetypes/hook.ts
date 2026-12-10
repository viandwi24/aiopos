// What the cashier asks synchronously: the price of a variant for a cart, and the extra mutations of a paid cart.
// The slot component of the module fills `state` (it knows the cart and the local store); importing this file
// registers the hooks, so they are live whenever the module's chunk is loaded. While the module is off its chunk
// never loads and these hooks never exist: the cashier is the cashier without the module.
import { registerPriceHook } from "../../cashier/price-hooks";
import { registerSaleHook } from "../../cashier/sale-hooks";
import { registry } from "../index";
import { PriceIndex, tagMutation } from "./logic";
import { PRICE_TYPES_KEY } from "./rows";

interface Pin {
  customerId: string | null;
  typeId: string | null;
}

/** The data the hooks read, and the type each cart is priced with. */
export const shared: { index: PriceIndex; pins: Map<string, Pin> } = {
  index: new PriceIndex([], [], []),
  pins: new Map(),
};

/** The module is on for this business (the registry knows it from the `business_module` entity). */
const on = (): boolean => registry.isActive(PRICE_TYPES_KEY);

const KEEP = 20;

/**
 * Remember which type a cart is priced with. The type is taken when the customer is put on the cart and stays until
 * the customer changes: the owner changing the customer's type meanwhile does not touch lines already priced.
 * Returns true when the cart's type changed, so lines must be priced again (not on the first look at a cart).
 */
export function pinCart(cartId: string, customerId: string | null): boolean {
  const before = shared.pins.get(cartId);
  if (before && before.customerId === customerId) return false;
  const next: Pin = { customerId, typeId: shared.index.typeOf(customerId) };
  shared.pins.delete(cartId);
  shared.pins.set(cartId, next);
  for (const k of [...shared.pins.keys()].slice(0, Math.max(0, shared.pins.size - KEEP)))
    shared.pins.delete(k);
  return before !== undefined && before.typeId !== next.typeId;
}

export function pinnedType(cartId: string): string | null {
  return shared.pins.get(cartId)?.typeId ?? null;
}

registerPriceHook((cartId, variantId) => {
  if (!on()) return null;
  return shared.index.priceFor(pinnedType(cartId), variantId);
});

registerSaleHook((cart) => (on() ? tagMutation(cart, pinnedType(cart.id)) : []));
