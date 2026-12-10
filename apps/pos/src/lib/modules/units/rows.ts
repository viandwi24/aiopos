// The local copy of the sync entity of the module retail.units (docs/specs/modules/retail-units.md): `variant_units`,
// one record per variant that has unit settings (id = variant id). Pure: no storage, no screen. The core imports only
// this file (the store opens the table, `modules/apply.ts` writes it); the components of the module load lazily.

import type { PriceTier } from "@pos/contracts";
import type { Change, LocalStore, Row } from "@pos/sync";

export const UNITS_KEY = "retail.units";
export const UNITS_TABLE = "variant_units";
export const UNITS_TABLES = [UNITS_TABLE];
/** Mutation type of the module (offline-sync.md). */
export const LINES_MUTATION = "retail.units.lines" as const;

type Data = Record<string, unknown>;
const isData = (v: unknown): v is Data => typeof v === "object" && v !== null && !Array.isArray(v);
const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const int = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) ? v : null);

export interface UnitRow {
  id: string;
  name: string;
  factor_milli: number;
  price: number;
  barcode: string | null;
  tiers: PriceTier[];
}

export interface VariantUnitsRow extends Row {
  base_unit: string;
  base_tiers: PriceTier[];
  units: UnitRow[];
  archived_at?: string | null;
}

function readTiers(v: unknown): PriceTier[] | null {
  if (!Array.isArray(v)) return [];
  const out: PriceTier[] = [];
  for (const t of v) {
    if (!isData(t)) return null;
    const min = int(t.min_qty_milli);
    const price = int(t.price);
    if (min === null || price === null || min < 1 || price < 0) return null;
    out.push({ min_qty_milli: min, price });
  }
  return out;
}

/** The `variant_units` entity as a row; null when it cannot be read safely. */
export function readVariantUnits(id: string, d: unknown): VariantUnitsRow | null {
  if (!isData(d)) return null;
  const base = text(d.base_unit);
  const baseTiers = readTiers(d.base_tiers);
  if (!base || !baseTiers) return null;
  const units: UnitRow[] = [];
  if (Array.isArray(d.units)) {
    for (const u of d.units) {
      if (!isData(u)) return null;
      const uid = text(u.id);
      const name = text(u.name);
      const factor = int(u.factor_milli);
      const price = int(u.price);
      const tiers = readTiers(u.tiers);
      if (!uid || !name || factor === null || factor < 1 || price === null || price < 0 || !tiers)
        return null;
      units.push({ id: uid, name, factor_milli: factor, price, barcode: text(u.barcode), tiers });
    }
  }
  return { id, base_unit: base, base_tiers: baseTiers, units, archived_at: null };
}

/** "unknown": not an entity of this module, "bad": a malformed row (skipped), "ok": applied. */
export async function applyUnitsChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: (table: string, row: Row) => void,
): Promise<"unknown" | "bad" | "ok"> {
  if (c.entity !== "variant_units") return "unknown";
  if (c.op === "archive") {
    // The owner took the unit setup off the variant: it is sold in one unit again.
    const old = await store.get(UNITS_TABLE, id);
    put(UNITS_TABLE, {
      ...(old ?? { id, base_unit: "", base_tiers: [], units: [] }),
      id,
      archived_at: stamp,
    });
    return "ok";
  }
  const row = readVariantUnits(id, data);
  if (!row) return "bad";
  put(UNITS_TABLE, row);
  return "ok";
}
