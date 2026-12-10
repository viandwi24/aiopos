// The `receipt.extra_lines` hook of the module system (docs/architecture/module-system.md section 3): a module
// that is on may add a few text rows to the receipt. The core knows nothing of the module; the module registers a
// function when its code loads. At most three rows, and a failing function adds nothing (a module never stops a print).
import type { ReceiptNote } from "@pos/ui/print";
import type { Cart, CartLine } from "../types";

export const MAX_EXTRA_LINES = 3;

type ExtraLines = (cart: Cart) => ReceiptNote[];

const hooks = new Set<ExtraLines>();

/** Registers a function that returns extra receipt rows for the cart that was paid. Returns the way to unregister. */
export function registerReceiptExtraLines(hook: ExtraLines): () => void {
  hooks.add(hook);
  return () => hooks.delete(hook);
}

/** The extra rows of every registered module, in registration order, at most `MAX_EXTRA_LINES`. */
export function receiptExtraLines(cart: Cart): ReceiptNote[] {
  const out: ReceiptNote[] = [];
  for (const hook of hooks) {
    try {
      out.push(...hook(cart));
    } catch {
      // see above
    }
  }
  return out.slice(0, MAX_EXTRA_LINES);
}

type LineDetails = (line: CartLine) => string[];

const detailHooks = new Set<LineDetails>();

/**
 * Registers a function that returns small text rows under one receipt line (a bundle's contents). The same family as
 * `registerReceiptExtraLines`, per line and not limited to three rows; a failing function adds nothing.
 */
export function registerReceiptLineDetails(hook: LineDetails): () => void {
  detailHooks.add(hook);
  return () => detailHooks.delete(hook);
}

/** The detail rows every registered module adds to a receipt line. */
export function receiptLineDetails(line: CartLine): string[] {
  const out: string[] = [];
  for (const hook of detailHooks) {
    try {
      out.push(...hook(line));
    } catch {
      // see above
    }
  }
  return out;
}
