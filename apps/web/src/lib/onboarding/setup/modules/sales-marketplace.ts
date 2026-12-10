import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const salesMarketplaceSetup: ModuleSetup = {
  key: "sales.marketplace",
  group: "online",
  questionKey: "setup.modules.sales_marketplace.question",
  descriptionKey: "setup.modules.sales_marketplace.description",
  illustration: "module-sales-marketplace",
  weight: 100,
  fit: fitMapOf("sales.marketplace"),
  triggers: { selling: ["marketplace"] },
  dependsOn: [],
  honesty: "mock",
  effects: [{ kind: "enable_module" }],
};
