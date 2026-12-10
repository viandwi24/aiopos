// Mutations a module wants written in the same local transaction as the paid order (module-system.md section 3.3
// family: the core knows nothing of the module; the module registers a function when its code loads). The
// loyalty module uses it to queue `loyalty.redeem` right after `order.complete`, so a paid order and its
// redemption are never apart (the pattern of `receipt.link`).

import type { Mutation, MutationType } from "@pos/sync";
import type { Cart } from "./types";

export interface ExtraMutation {
  type: MutationType;
  payload: Mutation["payload"];
}

type SaleHook = (cart: Cart) => ExtraMutation[];

const hooks = new Set<SaleHook>();

/** Registers a function that returns the extra mutations of a cart about to be paid. Returns the way to unregister. */
export function registerSaleHook(hook: SaleHook): () => void {
  hooks.add(hook);
  return () => hooks.delete(hook);
}

/** Every module's extra mutations for the cart, in registration order. A failing hook adds nothing. */
export function saleMutations(cart: Cart): ExtraMutation[] {
  const out: ExtraMutation[] = [];
  for (const hook of hooks) {
    try {
      out.push(...hook(cart));
    } catch {
      // a module must never stop a sale
    }
  }
  return out;
}
