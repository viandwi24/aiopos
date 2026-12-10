import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const retailBundlesSetup: ModuleSetup = {
  key: "retail.bundles",
  group: "stock",
  questionKey: "setup.modules.retail_bundles.question",
  descriptionKey: "setup.modules.retail_bundles.description",
  illustration: "module-retail-bundles",
  weight: 170,
  fit: fitMapOf("retail.bundles"),
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
