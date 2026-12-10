// "Buatkan barcode internal" (PAR-15): an EAN-13 starting with 2 (in-store use) that no variant of the business has.
// Uniqueness is checked with the same search the SKU warning uses (`GET /products?q=`, archived included); the server
// has no unique rule for barcodes, so the check is by search, and a rare race is acceptable (two variants sharing a
// printed code only means the cashier finds the first one).
import { internalEan13 } from "@pos/ui/barcode";
import type { CatalogApi, Result } from "../catalog/api.js";
import type { Product } from "../catalog/summary.js";

type Random = (bytes: Uint8Array) => Uint8Array;

/** 11 random decimal digits. Rejection sampling, so every digit is equally likely. */
export function randomDigits(count: number, random: Random = (b) => crypto.getRandomValues(b)): string {
  let out = "";
  while (out.length < count) {
    for (const byte of random(new Uint8Array(count * 2))) {
      if (byte < 250 && out.length < count) out += byte % 10;
    }
  }
  return out;
}

export const INTERNAL_TRIES = 5;

/** The calls it makes, so a test can stand in for the API. */
export type InternalApi = Pick<CatalogApi, "listProducts" | "getProduct" | "updateVariant">;

/** True when no variant in `products` already has `code` as barcode or SKU. */
export function codeFree(products: readonly Product[], code: string): boolean {
  return !products.some((p) => p.variants.some((v) => v.barcode === code || v.sku === code));
}

/**
 * Finds a free internal code and saves it on the variant. Returns the saved product, or the problem. `null` data
 * is not possible: after INTERNAL_TRIES busy codes it gives a `barcode_unavailable` problem.
 */
export async function assignInternalBarcode(
  api: InternalApi,
  productId: string,
  variantId: string,
  random?: Random,
): Promise<Result<Product>> {
  for (let attempt = 0; attempt < INTERNAL_TRIES; attempt++) {
    const code = internalEan13(randomDigits(11, random));
    const found = await api.listProducts({ q: code, includeArchived: true });
    if (!found.ok) return found;
    if (!codeFree(found.data.items ?? [], code)) continue;
    const current = await api.getProduct(productId);
    if (!current.ok) return current;
    return api.updateVariant(productId, variantId, { barcode: code }, current.etag);
  }
  return { ok: false, problem: { status: 409, code: "barcode_unavailable" } };
}
