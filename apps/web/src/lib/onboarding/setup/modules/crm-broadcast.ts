import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const crmBroadcastSetup: ModuleSetup = {
  key: "crm.broadcast",
  group: "customers",
  questionKey: "setup.modules.crm_broadcast.question",
  descriptionKey: "setup.modules.crm_broadcast.description",
  illustration: "module-crm-broadcast",
  weight: 80,
  fit: fitMapOf("crm.broadcast"),
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
