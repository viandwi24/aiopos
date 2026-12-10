import type { Schemas } from "@pos/contracts";
import { formatIDR } from "@pos/ui";

export type Product = Schemas["Product"];
export type Variant = Schemas["Variant"];
export type Category = Schemas["Category"];

/** Variants a cashier can sell: not archived. A product with all variants archived shows its last prices. */
export function activeVariants(product: Product): Variant[] {
  const active = product.variants.filter((v) => !v.archived);
  return active.length > 0 ? active : product.variants;
}

/** `Rp15.000` for one price, `Rp12.000 – Rp18.000` for a range. */
export function priceLabel(product: Product): string {
  const prices = activeVariants(product).map((v) => v.price);
  if (prices.length === 0) return "";
  const low = Math.min(...prices);
  const high = Math.max(...prices);
  return low === high ? formatIDR(low) : `${formatIDR(low)} – ${formatIDR(high)}`;
}

/** Costs that are set; null when no variant has one. */
export function costLabel(product: Product): string | null {
  const costs = activeVariants(product).flatMap((v) => (v.cost == null ? [] : [v.cost]));
  if (costs.length === 0) return null;
  const low = Math.min(...costs);
  const high = Math.max(...costs);
  return low === high ? formatIDR(low) : `${formatIDR(low)} – ${formatIDR(high)}`;
}

/** The variant the form edits when a product has only the default one. */
export function defaultVariant(product: Product): Variant | undefined {
  return product.variants.find((v) => v.is_default) ?? product.variants[0];
}

/** More than the hidden default variant: the form then lists variants (CORE-08 rule 2). */
export function hasRealVariants(product: Product): boolean {
  return product.variants.length > 1;
}
