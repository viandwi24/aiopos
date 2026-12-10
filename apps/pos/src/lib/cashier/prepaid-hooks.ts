// Where a module may say that an order on screen was already paid before it reached the till (the QR order paid by
// QRIS on the guest's phone, MOD-04 PAR-11). The core never reads a module's data: the module registers a function
// when its code loads and the engine asks it when "Bayar" opens. A hook that answers null (or throws) leaves the
// payment screen as it is; the cashier is the cashier without the module.

/** QRIS money the server already captured for an order: the payment intent, its amount and the QRIS method. */
export interface Prepaid {
  intent_id: string;
  amount: number;
  method_code: string;
}

export type PrepaidHook = (cartId: string) => Promise<Prepaid | null>;

const hooks = new Set<PrepaidHook>();

/** Registers a prepaid hook. Returns the way to unregister. */
export function registerPrepaidHook(hook: PrepaidHook): () => void {
  hooks.add(hook);
  return () => hooks.delete(hook);
}

/** The first module's prepaid QRIS for a cart; null when none (the usual case). */
export async function prepaidFor(cartId: string): Promise<Prepaid | null> {
  for (const hook of hooks) {
    try {
      const found = await hook(cartId);
      if (found && Number.isSafeInteger(found.amount) && found.amount > 0) return found;
    } catch {
      // a module must never stop a sale
    }
  }
  return null;
}
