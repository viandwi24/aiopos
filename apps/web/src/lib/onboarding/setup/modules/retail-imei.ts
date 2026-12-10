import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const retailImeiSetup: ModuleSetup = {
  key: "retail.imei",
  group: "stock",
  questionKey: "setup.modules.retail_imei.question",
  descriptionKey: "setup.modules.retail_imei.description",
  illustration: "module-retail-imei",
  weight: 160,
  fit: fitMapOf("retail.imei"),
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
