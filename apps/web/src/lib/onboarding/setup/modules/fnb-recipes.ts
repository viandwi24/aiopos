import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const fnbRecipesSetup: ModuleSetup = {
  key: "fnb.recipes",
  group: "fnb",
  questionKey: "setup.modules.fnb_recipes.question",
  descriptionKey: "setup.modules.fnb_recipes.description",
  illustration: "module-fnb-recipes",
  weight: 40,
  fit: fitMapOf("fnb.recipes"),
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
