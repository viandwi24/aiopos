import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const fnbTablesSetup: ModuleSetup = {
  key: "fnb.tables",
  group: "fnb",
  questionKey: "setup.modules.fnb_tables.question",
  descriptionKey: "setup.modules.fnb_tables.description",
  illustration: "module-fnb-tables",
  weight: 10,
  fit: fitMapOf("fnb.tables"),
  triggers: { selling: ["dine_in"] },
  dependsOn: [],
  inline: [{ kind: "count", id: "count", labelKey: "setup.inputs.tableCount", min: 1, max: 40, default: 10 }],
  effects: [{ kind: "enable_module" }, { kind: "call", op: "fnb.tables.bulk_create", from: ["count"] }],
};
