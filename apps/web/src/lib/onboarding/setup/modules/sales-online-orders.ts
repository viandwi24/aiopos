import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const salesOnlineOrdersSetup: ModuleSetup = {
  key: "sales.online_orders",
  group: "online",
  questionKey: "setup.modules.sales_online_orders.question",
  descriptionKey: "setup.modules.sales_online_orders.description",
  illustration: "module-sales-online-orders",
  weight: 90,
  fit: fitMapOf("sales.online_orders"),
  triggers: { selling: ["delivery_apps"] },
  dependsOn: [],
  inline: [
    { kind: "checkbox", id: "default_channels", labelKey: "setup.inputs.defaultChannels", default: true },
  ],
  effects: [
    { kind: "enable_module" },
    { kind: "call", op: "online.default_channels", from: ["default_channels"] },
  ],
};
