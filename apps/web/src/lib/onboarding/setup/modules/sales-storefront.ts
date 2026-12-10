import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const salesStorefrontSetup: ModuleSetup = {
  key: "sales.storefront",
  group: "online",
  questionKey: "setup.modules.sales_storefront.question",
  descriptionKey: "setup.modules.sales_storefront.description",
  illustration: "module-sales-storefront",
  weight: 110,
  fit: fitMapOf("sales.storefront"),
  triggers: { selling: ["online_store"] },
  dependsOn: [],
  inline: [
    {
      kind: "text",
      id: "slug",
      labelKey: "setup.inputs.storeAddress",
      maxLength: 40,
      derive: "slug_from_business_name",
    },
  ],
  effects: [{ kind: "enable_module" }, { kind: "call", op: "storefront.set_slug", from: ["slug"] }],
};
