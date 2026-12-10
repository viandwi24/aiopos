// The unit setups the cashier knows, in memory, so the engine can ask synchronously (offline, no fetch). The slot
// component of the module fills it from the local store whenever a sync run ends; it empties it when the module goes
// off. Pure apart from the module-level maps.

import type { UnitChoice, VariantUnits } from "../../cashier/unit-hooks";
import type { VariantUnitsRow } from "./rows";

let byVariant = new Map<string, VariantUnitsRow>();
let byBarcode = new Map<string, { variant_id: string; unit: UnitChoice }>();

export function setUnits(rows: ReadonlyArray<VariantUnitsRow>): void {
  const variants = new Map<string, VariantUnitsRow>();
  const codes = new Map<string, { variant_id: string; unit: UnitChoice }>();
  for (const r of rows) {
    if (r.archived_at) continue;
    variants.set(r.id, r);
    for (const u of r.units) if (u.barcode) codes.set(u.barcode, { variant_id: r.id, unit: toChoice(u) });
  }
  byVariant = variants;
  byBarcode = codes;
}

export function clearUnits(): void {
  setUnits([]);
}

export function rowOf(variantId: string): VariantUnitsRow | undefined {
  return byVariant.get(variantId);
}

export function codeOf(code: string): { variant_id: string; unit: UnitChoice } | undefined {
  return byBarcode.get(code.trim());
}

function toChoice(u: VariantUnitsRow["units"][number]): UnitChoice {
  return { id: u.id, name: u.name, factor_milli: u.factor_milli, price: u.price, barcode: u.barcode };
}

export function setupOf(variantId: string): VariantUnits | null {
  const r = byVariant.get(variantId);
  return r ? { base_name: r.base_unit, units: r.units.map(toChoice) } : null;
}
