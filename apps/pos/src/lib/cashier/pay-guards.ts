// A check a module may run before the cashier opens the payment screen ("Bayar"). The core knows nothing of the
// module; the module registers a function when its code loads (the same family as sale-hooks.ts). A guard that
// returns a problem stops "Bayar" with that message, and may name the cart lines to highlight. Guards must be
// synchronous and offline (they read what the module keeps in memory). A guard that throws blocks nothing: a module
// never stops a sale by failing.

import { uncovered } from "./discounts";
import type { Notice } from "./engine-state";
import type { Cart } from "./types";

export interface PayProblem {
  /** Indonesian sentence shown to the cashier. */
  message: string;
  /** Cart line ids to highlight. */
  lineIds?: string[];
}

type PayGuard = (cart: Cart) => PayProblem | null;

const guards = new Set<PayGuard>();

/** Registers a pre-pay check. Returns the way to unregister. */
export function registerPayGuard(guard: PayGuard): () => void {
  guards.add(guard);
  return () => guards.delete(guard);
}

/** The first problem a guard reports for the cart, or null when "Bayar" may go on. Highlights of all guards are merged. */
export function payProblem(cart: Cart): PayProblem | null {
  let found: PayProblem | null = null;
  for (const guard of guards) {
    try {
      const p = guard(cart);
      if (!p) continue;
      found = found
        ? { message: found.message, lineIds: [...(found.lineIds ?? []), ...(p.lineIds ?? [])] }
        : p;
    } catch {
      // a module must never stop a sale
    }
  }
  return found;
}

/**
 * What stops "Bayar" for this cart, or null: first a discount that grew past what was approved (`limits`: approver id
 * to limit), then the checks modules registered.
 */
export function payStop(cart: Cart, limits: ReadonlyMap<string, number>): Notice | null {
  if (uncovered(cart, (id) => limits.get(id) ?? 0).length > 0) return { kind: "discount_uncovered" };
  const p = payProblem(cart);
  return p ? { kind: "pay_blocked", message: p.message } : null;
}
