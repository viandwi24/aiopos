import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const retailPriceTypesSetup: ModuleSetup = {
  key: "retail.price_types",
  group: "customers",
  questionKey: "setup.modules.retail_price_types.question",
  descriptionKey: "setup.modules.retail_price_types.description",
  illustration: "module-retail-price-types",
  weight: 140,
  fit: fitMapOf("retail.price_types"),
  triggers: { selling: ["wholesale"] },
  dependsOn: [],
  inline: [
    {
      kind: "multi",
      id: "names",
      labelKey: "setup.inputs.priceTypeNames",
      options: ["Umum", "Reseller", "Grosir", "Member"],
      defaults: [],
    },
  ],
  effects: [{ kind: "enable_module" }, { kind: "call", op: "pricetypes.create_named", from: ["names"] }],
};
