// What the cashier knows synchronously about bundles, in memory (offline, no fetch): the contents text per bundle
// product. The slot component fills it from the local store after every sync run; the receipt hook reads it. Pure
// apart from the module-level map.

import type { BundleRow } from "./rows";

let texts = new Map<string, string>();

interface Named {
  id: string;
  product_id: string;
  name?: string | null;
  archived_at?: string | null;
}
interface Product {
  id: string;
  name: string;
}

/** "2× Kopi Susu, 1× Roti Bakar", names as the cart line shows them (product, then variant name when it has one). */
export function contentsText(
  b: BundleRow,
  variants: ReadonlyMap<string, Named>,
  products: ReadonlyMap<string, Product>,
): string {
  const parts: string[] = [];
  for (const c of b.components) {
    const v = variants.get(c.variant_id);
    const p = v ? products.get(v.product_id) : undefined;
    if (!v || !p) continue;
    parts.push(`${c.qty}× ${v.name ? `${p.name} ${v.name}` : p.name}`);
  }
  return parts.join(", ");
}

export function setBundles(
  bundles: ReadonlyArray<BundleRow>,
  variants: ReadonlyArray<Named>,
  products: ReadonlyArray<Product>,
): void {
  const vm = new Map(variants.map((v) => [v.id, v]));
  const pm = new Map(products.map((p) => [p.id, p]));
  const next = new Map<string, string>();
  for (const b of bundles) {
    if (b.archived_at) continue;
    const t = contentsText(b, vm, pm);
    if (t !== "") next.set(b.id, t);
  }
  texts = next;
}

export function clearBundles(): void {
  texts = new Map();
}

/** The contents of a bundle product ("2× Kopi, 1× Roti"), or undefined for an ordinary product. */
export function contentsOf(productId: string): string | undefined {
  return texts.get(productId);
}
