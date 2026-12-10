import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const retailUnitsSetup: ModuleSetup = {
  key: "retail.units",
  group: "stock",
  questionKey: "setup.modules.retail_units.question",
  descriptionKey: "setup.modules.retail_units.description",
  illustration: "module-retail-units",
  weight: 150,
  fit: fitMapOf("retail.units"),
  triggers: { selling: ["wholesale"] },
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
