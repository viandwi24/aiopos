import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const financeAccountingSetup: ModuleSetup = {
  key: "finance.accounting",
  group: "stock",
  questionKey: "setup.modules.finance_accounting.question",
  descriptionKey: "setup.modules.finance_accounting.description",
  illustration: "module-finance-accounting",
  weight: 60,
  fit: fitMapOf("finance.accounting"),
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
