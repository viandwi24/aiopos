// What the cashier may ask a module about the units of a variant (retail.units): the extra units a product can be
// sold in, and which variant and unit a scanned code names. The module keeps its data in memory (loaded from the
// local store) and registers these when its code loads; the core never reads the module's tables. With no module on
// nothing is registered and every answer is "no units": the cashier is the cashier without the module.

export interface UnitChoice {
  /** The extra unit's id. */
  id: string;
  name: string;
  /** Base units in one of this unit, thousandths. */
  factor_milli: number;
  /** Price of one of this unit, rupiah. */
  price: number;
  barcode: string | null;
}

export interface VariantUnits {
  /** Name of the base unit ("pcs"). */
  base_name: string;
  /** Extra units, in the owner's order. May be empty (the variant only has wholesale tiers). */
  units: UnitChoice[];
}

export type UnitsHook = (variantId: string) => VariantUnits | null;
export type UnitBarcodeHook = (code: string) => { variant_id: string; unit: UnitChoice } | null;

const hooks = new Set<UnitsHook>();
const barcodeHooks = new Set<UnitBarcodeHook>();

export function registerUnitsHook(hook: UnitsHook): () => void {
  hooks.add(hook);
  return () => hooks.delete(hook);
}

export function registerUnitBarcodeHook(hook: UnitBarcodeHook): () => void {
  barcodeHooks.add(hook);
  return () => barcodeHooks.delete(hook);
}

/** The unit setup of a variant; null when no module has one (the variant is sold as it always was). */
export function unitsOf(variantId: string): VariantUnits | null {
  for (const hook of hooks) {
    try {
      const v = hook(variantId);
      if (v) return v;
    } catch {
      // a module must never stop a sale
    }
  }
  return null;
}

/** The variant and extra unit a code names; null when it is nobody's unit barcode. */
export function unitByBarcode(code: string): { variant_id: string; unit: UnitChoice } | null {
  for (const hook of barcodeHooks) {
    try {
      const v = hook(code);
      if (v) return v;
    } catch {
      // a module must never stop a sale
    }
  }
  return null;
}
