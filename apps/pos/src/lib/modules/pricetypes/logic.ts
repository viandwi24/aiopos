// The price rule of the module, pure. A customer has at most one type; a type may have a price per variant. The price
// of a line comes from the type of the customer on the cart, and only for the base unit (docs/specs/modules/
// retail-price-types.md). The core's money is untouched: the price is only the unit price that goes into the order.

import type { Cart } from "../../cashier/types";
import { type CustomerTypeRow, type PriceRow, TAG_MUTATION, type TypeRow } from "./rows";

export class PriceIndex {
  readonly #types = new Map<string, TypeRow>();
  readonly #prices = new Map<string, number>();
  readonly #customers = new Map<string, string>();

  constructor(
    types: ReadonlyArray<TypeRow>,
    prices: ReadonlyArray<PriceRow>,
    customers: ReadonlyArray<CustomerTypeRow>,
  ) {
    for (const t of types) if (!t.archived_at) this.#types.set(t.id, t);
    for (const p of prices) {
      // A price of an archived (or unknown) type is not used.
      if (!p.archived_at && this.#types.has(p.type_id))
        this.#prices.set(`${p.type_id}:${p.variant_id}`, p.price);
    }
    for (const c of customers)
      if (c.type_id && this.#types.has(c.type_id)) this.#customers.set(c.id, c.type_id);
  }

  /** Active types, in the order the owner set. */
  types(): TypeRow[] {
    return [...this.#types.values()].sort((a, b) => a.sort - b.sort || a.name.localeCompare(b.name));
  }

  typeName(typeId: string): string | null {
    return this.#types.get(typeId)?.name ?? null;
  }

  /** The type of a customer, null when they have none (or it was archived). */
  typeOf(customerId: string | null | undefined): string | null {
    return customerId ? (this.#customers.get(customerId) ?? null) : null;
  }

  /** The price of a variant for a type; null when the type has none (the ordinary price applies). */
  priceFor(typeId: string | null, variantId: string): number | null {
    if (!typeId) return null;
    return this.#prices.get(`${typeId}:${variantId}`) ?? null;
  }
}

/** `retail.price_types.tag` for a sale priced with a type, written right after `order.complete`. */
export function tagMutation(
  cart: Pick<Cart, "id">,
  typeId: string | null,
): { type: typeof TAG_MUTATION; payload: Record<string, unknown> }[] {
  return typeId ? [{ type: TAG_MUTATION, payload: { order_id: cart.id, type_id: typeId } }] : [];
}
