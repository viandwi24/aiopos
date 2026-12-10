// The local copy of the sync entity of the module retail.bundles (docs/specs/modules/retail-bundles.md): `bundle`,
// what one bundle product holds (id = product id). The till sells a bundle like any product; the rows only let it show
// the contents under the cart line and on the printed receipt. Pure: no storage, no screen. The core imports only this
// file (the store opens the table, `modules/apply.ts` writes it); the components of the module load lazily.

import type { Change, LocalStore, Row } from "@pos/sync";

export const BUNDLES_KEY = "retail.bundles";
export const BUNDLE_TABLE = "bundle";
export const BUNDLES_TABLES = [BUNDLE_TABLE];

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);

export interface BundleComponent {
  variant_id: string;
  /** Pieces of the variant in one bundle. */
  qty: number;
}

export interface BundleRow extends Row {
  components: BundleComponent[];
  archived_at?: string | null;
}

/** The `bundle` entity as a row; null when it cannot be read safely. */
export function readBundle(id: string, d: unknown): BundleRow | null {
  if (!isData(d) || !Array.isArray(d.components)) return null;
  const components: BundleComponent[] = [];
  for (const c of d.components) {
    if (!isData(c)) return null;
    const variant = text(c.variant_id);
    const qty = typeof c.qty === "number" && Number.isSafeInteger(c.qty) && c.qty > 0 ? c.qty : null;
    if (!variant || qty === null) return null;
    components.push({ variant_id: variant, qty });
  }
  return { id, components, archived_at: null };
}

/** "unknown": not an entity of this module, "bad": a malformed row (skipped), "ok": applied. */
export async function applyBundlesChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: (table: string, row: Row) => void,
): Promise<"unknown" | "bad" | "ok"> {
  if (c.entity !== "bundle") return "unknown";
  if (c.op === "archive") {
    // The bundle was released: the product is a plain one again. The row stays archived.
    const old = await store.get(BUNDLE_TABLE, id);
    put(BUNDLE_TABLE, { ...(old ?? { id, components: [] }), id, archived_at: stamp });
    return "ok";
  }
  const row = readBundle(id, data);
  if (!row) return "bad";
  put(BUNDLE_TABLE, row);
  return "ok";
}
