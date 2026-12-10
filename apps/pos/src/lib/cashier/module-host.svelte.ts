// What the cashier lends to a module's components (docs/architecture/module-system.md section 3.4). The slots hand
// a component only the props of their place (`cart`, ...); a module that must read the device's data or queue a
// mutation (the tables module) reaches the device through this host. It carries no rule of any module, and the
// cashier never imports a module for it: modules import this file, not the other way round. (The cashier does import
// the small pure rows.ts files of the modules it ships, to open their local tables and apply their synced entities;
// components and logic load lazily. A known limit, accepted while the module list is fixed at build time.)

import type { LocalStore } from "@pos/sync";
import type { PrintTransport } from "@pos/ui/print";
import type { DiscountInput, DiscountTarget } from "./discounts";
import type { ExternalBill } from "./engine-bills";
import type { CashierState, DiscountResult } from "./engine-state";
import type { CashierSession, PaymentMethod } from "./types";

export interface ModuleHost {
  store: LocalStore;
  /** The sale screen's state; reading it inside `$effect` or `$derived` tracks changes. */
  state: () => CashierState;
  /** Changes whenever a sync run ends (pull applied, outbox answered); read it to reload module data. */
  syncTick: () => unknown;
  session: () => Promise<CashierSession | undefined>;
  /** Put an open bill on screen (the same call as the "Tagihan" list). */
  openBill: (id: string) => Promise<"ok" | "gone" | "unsaved" | "busy">;
  /** An open bill from lines that are not the cart's (a QR order accepted at the till): saved like "Simpan". */
  saveExternalBill?: (input: ExternalBill) => Promise<{ order_id: string } | null>;
  /** Send soon: something was queued. */
  kick: () => void;
  /** Put one more of a variant on the cart on screen (it takes the price a module's price hook names). `separate` always makes a new line; the line id comes back. */
  add?: (
    productId: string,
    variantId: string,
    qtyMilli: number,
    opts?: { separate?: boolean },
  ) => string | null;
  /** The cart's price list changed (a module's price hook answers differently now): unsaved lines are re-priced. */
  reprice?: () => void;
  /** One payment of the amount due with a method (the tender screen must be open). */
  payWith?: (method: PaymentMethod, amount: number) => Promise<void>;
  /** The live printer, or undefined while none is chosen (kitchen tickets, other module slips). */
  printer?: () => PrintTransport | undefined;
  /**
   * A discount of the module's own rules on the cart (promo, points): the reason must start with `modul:` so it
   * needs no supervisor PIN. Works on the sale screen and on the tender screen before any amount is entered.
   */
  discount?: {
    apply: (target: DiscountTarget, input: DiscountInput) => Promise<DiscountResult>;
    remove: (target: DiscountTarget) => void;
  };
}

let current = $state.raw<ModuleHost | null>(null);

/** Set once by `openCashier`; null while the cashier is not open. */
export function setModuleHost(host: ModuleHost | null): void {
  current = host;
}

export function getModuleHost(): ModuleHost | null {
  return current;
}

/**
 * Two moments of the open-bill flow a module may hook into, set by a module component while it is on screen:
 * a label for a bill that is about to be saved (so "Simpan" needs no typing), and the bill having been saved.
 */
export const billHooks: {
  labelFor?: (cartId: string) => string | null;
  saved?: (cartId: string) => void | Promise<void>;
} = {};

/** Functions that want to hear that a cart became an open bill (several modules may; `billHooks.saved` is one). */
const savedListeners = new Set<(cartId: string) => void | Promise<void>>();

/** Registers a listener for "the cart was saved as an open bill". Returns the way to unregister. */
export function onBillSaved(fn: (cartId: string) => void | Promise<void>): () => void {
  savedListeners.add(fn);
  return () => savedListeners.delete(fn);
}

/** The cashier calls this once a bill was saved: `billHooks.saved` and every listener, none able to stop the others. */
export function announceBillSaved(cartId: string): void {
  for (const fn of [billHooks.saved, ...savedListeners]) {
    try {
      void Promise.resolve(fn?.(cartId)).catch(() => undefined);
    } catch {
      // a module must never stop a sale
    }
  }
}
