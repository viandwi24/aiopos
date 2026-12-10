import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const fnbKitchenSetup: ModuleSetup = {
  key: "fnb.kitchen",
  group: "fnb",
  questionKey: "setup.modules.fnb_kitchen.question",
  descriptionKey: "setup.modules.fnb_kitchen.description",
  illustration: "module-fnb-kitchen",
  weight: 20,
  fit: fitMapOf("fnb.kitchen"),
  triggers: { selling: ["dine_in"] },
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
