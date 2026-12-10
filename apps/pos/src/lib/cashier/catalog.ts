// Catalog for the cashier: turns the server rows (as they sit in the local store) into products with
// their variants, and answers search, category filter and barcode lookups. Pure, no storage.

import type { Catalog, CatalogProduct, CatalogVariant, Category, ModifierGroup } from "./types";

/** Table names in the local store (same as schema.sql). */
export const CATALOG_TABLES = ["categories", "products", "product_variants", "modifier_groups"] as const;

/** A `modifier_groups` row as sync/apply.ts writes it (the entity with its active options inside). */
export interface RawModifierGroup {
  id: string;
  name: string;
  min_select?: number | null;
  max_select?: number | null;
  sort?: number | null;
  options?: ReadonlyArray<{ id?: unknown; name?: unknown; price_delta?: unknown; sort?: unknown }> | null;
  archived_at?: string | null;
}

export interface RawCategory {
  id: string;
  name: string;
  sort?: number | null;
  archived_at?: string | null;
}

export interface RawProduct {
  id: string;
  category_id?: string | null;
  name: string;
  kind?: string | null;
  track_stock?: boolean | null;
  tax_exempt?: boolean | null;
  fee_flag?: boolean | null;
  /** Photo (PAR-01): a file id the cashier fetches once as a thumbnail; absent for most products. */
  image_file_id?: string | null;
  modifier_group_ids?: ReadonlyArray<string> | null;
  archived_at?: string | null;
}

export interface RawVariant {
  id: string;
  product_id: string;
  name?: string | null;
  is_default?: boolean | null;
  sku?: string | null;
  barcode?: string | null;
  /** Rupiah. bigint columns can arrive as numeric strings. */
  price: number | string;
  sort?: number | null;
  archived_at?: string | null;
}

function toRupiah(v: number | string): number | null {
  const n = typeof v === "string" ? Number(v) : v;
  return Number.isSafeInteger(n) && n >= 0 ? n : null;
}

const bySort = <T extends { sort?: number | null; name?: string | null }>(a: T, b: T): number =>
  (a.sort ?? 0) - (b.sort ?? 0) || (a.name ?? "").localeCompare(b.name ?? "", "id");

/**
 * Live groups by id. A group whose limits cannot be met with its options is left out, so a product never asks
 * for a choice that cannot be made (the server refuses such a group too: `modifier_min_exceeds_options`).
 */
export function normalizeGroups(groups: ReadonlyArray<RawModifierGroup>): Record<string, ModifierGroup> {
  const out: Record<string, ModifierGroup> = {};
  for (const g of groups) {
    if (g.archived_at || typeof g.name !== "string" || g.name === "") continue;
    const options = (g.options ?? [])
      .map((o, i) => ({
        id: typeof o.id === "string" ? o.id : "",
        name: typeof o.name === "string" ? o.name : "",
        price_delta: typeof o.price_delta === "number" ? o.price_delta : -1,
        sort: typeof o.sort === "number" ? o.sort : i,
      }))
      .filter(
        (o) => o.id !== "" && o.name !== "" && Number.isSafeInteger(o.price_delta) && o.price_delta >= 0,
      )
      .sort((a, b) => a.sort - b.sort)
      .map(({ id, name, price_delta }) => ({ id, name, price_delta }));
    const min = Number.isSafeInteger(g.min_select) ? Number(g.min_select) : 0;
    const max = Number.isSafeInteger(g.max_select) ? Number(g.max_select) : 1;
    if (options.length === 0 || min < 0 || max < 1 || min > max || min > options.length) continue;
    out[g.id] = { id: g.id, name: g.name, min_select: min, max_select: max, options };
  }
  return out;
}

export function normalizeCatalog(
  categories: ReadonlyArray<RawCategory>,
  products: ReadonlyArray<RawProduct>,
  variants: ReadonlyArray<RawVariant>,
  groups: ReadonlyArray<RawModifierGroup> = [],
): Catalog {
  const modifierGroups = normalizeGroups(groups);
  const cats: Category[] = categories
    .filter((c) => !c.archived_at)
    .sort(bySort)
    .map((c, i) => ({ id: c.id, name: c.name, position: i }));
  const catIds = new Set(cats.map((c) => c.id));

  const variantsOf = new Map<string, CatalogVariant[]>();
  for (const v of [...variants].filter((x) => !x.archived_at).sort(bySort)) {
    const price = toRupiah(v.price);
    if (price === null) continue; // a broken price must never reach the cart
    const list = variantsOf.get(v.product_id) ?? [];
    list.push({
      id: v.id,
      name: v.name ?? "",
      sku: v.sku ?? "",
      barcode: v.barcode ? v.barcode : null,
      price,
      is_default: Boolean(v.is_default),
    });
    variantsOf.set(v.product_id, list);
  }

  const out: CatalogProduct[] = [];
  for (const p of [...products]
    .filter((x) => !x.archived_at)
    .sort((a, b) => a.name.localeCompare(b.name, "id"))) {
    const vs = variantsOf.get(p.id);
    if (!vs || vs.length === 0) continue; // nothing to sell
    // Exactly one default: the flagged one, else the first.
    const flagged = vs.findIndex((v) => v.is_default);
    const defaultIndex = Math.max(flagged, 0);
    out.push({
      id: p.id,
      name: p.name,
      category_id: p.category_id && catIds.has(p.category_id) ? p.category_id : null,
      kind: p.kind === "service" ? "service" : "item",
      tax_exempt: Boolean(p.tax_exempt),
      ...(p.fee_flag ? { fee_flag: true } : {}),
      track_stock: p.track_stock !== false,
      variants: vs.map((v, i) => ({ ...v, is_default: i === defaultIndex })),
      modifier_group_ids: (p.modifier_group_ids ?? []).filter((id) => id in modifierGroups),
      ...(p.image_file_id ? { image_file_id: p.image_file_id } : {}),
    });
  }
  return { categories: cats, products: out, modifierGroups };
}

/** Lower case, accents out, single spaces: "  Es   Téh " matches "es teh". */
export function fold(text: string): string {
  return text.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase().replace(/\s+/g, " ").trim();
}

/** Filter value for products whose category is empty or unknown on this device (e.g. an archived category). */
export const UNCATEGORIZED = "__none__";

/** `categoryId` null means all, `UNCATEGORIZED` the products without a known category. A query matches name, SKU or barcode of any variant; every word must match. */
export function filterProducts(
  products: ReadonlyArray<CatalogProduct>,
  categoryId: string | null,
  query: string,
): CatalogProduct[] {
  const words = fold(query).split(" ").filter(Boolean);
  return products.filter((p) => {
    if (categoryId === UNCATEGORIZED) {
      if (p.category_id !== null) return false;
    } else if (categoryId !== null && p.category_id !== categoryId) return false;
    if (words.length === 0) return true;
    const hay = fold([p.name, ...p.variants.flatMap((v) => [v.name, v.sku, v.barcode ?? ""])].join(" "));
    return words.every((w) => hay.includes(w));
  });
}

/** Exact SKU or barcode, ignoring case and outer spaces. This is what a scanner sends (CORE-11 rule 5). */
export function findByCode(
  products: ReadonlyArray<CatalogProduct>,
  code: string,
): { product: CatalogProduct; variant: CatalogVariant } | null {
  const wanted = code.trim().toLowerCase();
  if (wanted === "") return null;
  for (const product of products) {
    for (const variant of product.variants) {
      if (variant.sku.toLowerCase() === wanted || variant.barcode?.toLowerCase() === wanted) {
        return { product, variant };
      }
    }
  }
  return null;
}

export function defaultVariant(product: CatalogProduct): CatalogVariant {
  return product.variants.find((v) => v.is_default) ?? product.variants[0];
}

/** Price shown on the tile: the lowest variant price, and whether there are several. */
export function startingPrice(product: CatalogProduct): { price: number; from: boolean } {
  const prices = product.variants.map((v) => v.price);
  const price = Math.min(...prices);
  return { price, from: product.variants.length > 1 && prices.some((p) => p !== price) };
}
