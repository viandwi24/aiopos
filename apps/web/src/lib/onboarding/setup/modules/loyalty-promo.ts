import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const loyaltyPromoSetup: ModuleSetup = {
  key: "loyalty.promo",
  group: "customers",
  questionKey: "setup.modules.loyalty_promo.question",
  descriptionKey: "setup.modules.loyalty_promo.description",
  illustration: "module-loyalty-promo",
  weight: 70,
  fit: fitMapOf("loyalty.promo"),
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
