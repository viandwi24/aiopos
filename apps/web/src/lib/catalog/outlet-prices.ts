// Price per outlet (PKG-01): which override a variant has at an outlet, and what a typed price means. The server
// keeps the overrides and sends each tablet only its own outlet's price; this file never computes a total.
import type { Schemas } from "@pos/contracts";
import { parseRupiah } from "./price.js";

export type OutletPrice = Schemas["OutletPrice"];

/** The override of a variant at an outlet, or undefined when the outlet sells at the variant's own price. */
export function overrideOf(
  prices: readonly OutletPrice[],
  variantId: string,
  outletId: string,
): OutletPrice | undefined {
  return prices.find((p) => p.variant_id === variantId && p.outlet_id === outletId);
}

export type TypedPrice = { kind: "set"; price: number } | { kind: "clear" } | { kind: "invalid" };

/** What a typed price asks for: empty goes back to the variant's price, a rupiah amount sets an override. */
export function readTyped(input: string): TypedPrice {
  if (input.trim() === "") return { kind: "clear" };
  const price = parseRupiah(input);
  return price === null ? { kind: "invalid" } : { kind: "set", price };
}

/** The text an input starts with: the override as plain digits, empty when there is none. */
export function startText(price: OutletPrice | undefined): string {
  return price ? String(price.price) : "";
}

/** Whether the typed text differs from what is saved (so only changed rows need a save). */
export function changed(input: string, saved: OutletPrice | undefined): boolean {
  const typed = readTyped(input);
  if (typed.kind === "invalid") return true;
  if (typed.kind === "clear") return saved !== undefined;
  return saved?.price !== typed.price;
}
