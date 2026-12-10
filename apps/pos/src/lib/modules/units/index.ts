import type { ModuleDefinition } from "@pos/ui/modules";
import { UNITS_KEY } from "./rows.js";

/** Satuan dan grosir (PAR-06): the unit picker for a product sold in more than one unit, wholesale tiers by quantity. Lazy. */
export const unitsModule: ModuleDefinition = {
  id: UNITS_KEY,
  slots: {
    "cashier.product_unit_picker": () => import("./unit-picker.svelte"),
  },
};
