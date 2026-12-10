// The local copy of the three sync entities of the module retail.price_types (docs/specs/modules/retail-price-types.md):
// `price_type`, `price_type_price` (the price of a type on a variant) and `price_type_customer` (id = customer id).
// Pure: no storage, no screen. The core imports only this file (the store opens the tables, `modules/apply.ts`
// writes them); the components of the module load lazily.

import type { Change, LocalStore, Row } from "@pos/sync";

export const PRICE_TYPES_KEY = "retail.price_types";
export const TYPES_TABLE = "price_types";
export const PRICES_TABLE = "price_type_prices";
export const CUSTOMER_TYPES_TABLE = "price_type_customers";
export const PRICE_TYPE_TABLES = [TYPES_TABLE, PRICES_TABLE, CUSTOMER_TYPES_TABLE];
/** Mutation type of the module (offline-sync.md). */
export const TAG_MUTATION = "retail.price_types.tag" as const;

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);

export interface TypeRow extends Row {
  name: string;
  sort: number;
  archived_at?: string | null;
}

export interface PriceRow extends Row {
  type_id: string;
  variant_id: string;
  /** Rupiah, integer. */
  price: number;
  archived_at?: string | null;
}

export interface CustomerTypeRow extends Row {
  /** Null: the customer has no type (the row stays so the removal reaches the device). */
  type_id: string | null;
}

export function readType(id: string, d: unknown): TypeRow | null {
  if (!isData(d)) return null;
  const name = text(d.name);
  const sort = typeof d.sort === "number" && Number.isSafeInteger(d.sort) ? d.sort : 0;
  return name ? { id, name, sort, archived_at: null } : null;
}

export function readPrice(id: string, d: unknown): PriceRow | null {
  if (!isData(d)) return null;
  const typeId = text(d.type_id);
  const variantId = text(d.variant_id);
  const price = d.price;
  if (!typeId || !variantId || typeof price !== "number" || !Number.isSafeInteger(price) || price < 0)
    return null;
  return { id, type_id: typeId, variant_id: variantId, price, archived_at: null };
}

export function readCustomerType(id: string, d: unknown): CustomerTypeRow | null {
  if (!isData(d)) return null;
  if (d.type_id !== null && text(d.type_id) === null) return null;
  return { id, type_id: text(d.type_id) };
}

const TABLE_OF: Record<string, string> = {
  price_type: TYPES_TABLE,
  price_type_price: PRICES_TABLE,
  price_type_customer: CUSTOMER_TYPES_TABLE,
};

/** "unknown": not an entity of this module, "bad": a malformed row (skipped), "ok": applied. */
export async function applyPriceTypesChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: (table: string, row: Row) => void,
): Promise<"unknown" | "bad" | "ok"> {
  const table = TABLE_OF[c.entity ?? ""];
  if (!table) return "unknown";
  if (c.op === "archive") {
    // An archived type or a cleared price leaves the till; a customer's removal arrives as an upsert with no type.
    const old = (await store.get(table, id)) ?? { id };
    put(
      table,
      table === CUSTOMER_TYPES_TABLE ? { ...old, id, type_id: null } : { ...old, id, archived_at: stamp },
    );
    return "ok";
  }
  const row =
    table === TYPES_TABLE
      ? readType(id, data)
      : table === PRICES_TABLE
        ? readPrice(id, data)
        : readCustomerType(id, data);
  if (!row) return "bad";
  put(table, row);
  return "ok";
}
