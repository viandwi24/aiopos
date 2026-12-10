import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const inventoryPurchasingSetup: ModuleSetup = {
  key: "inventory.purchasing",
  group: "stock",
  questionKey: "setup.modules.inventory_purchasing.question",
  descriptionKey: "setup.modules.inventory_purchasing.description",
  illustration: "module-inventory-purchasing",
  weight: 50,
  fit: fitMapOf("inventory.purchasing"),
  dependsOn: [],
  worksBetterWith: ["fnb.recipes"],
  effects: [{ kind: "enable_module" }],
};
