import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const staffCommissionSetup: ModuleSetup = {
  key: "staff.commission",
  group: "team",
  questionKey: "setup.modules.staff_commission.question",
  descriptionKey: "setup.modules.staff_commission.description",
  illustration: "module-staff-commission",
  weight: 130,
  fit: fitMapOf("staff.commission"),
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
  nextSteps: [{ labelKey: "setup.next.commission", href: "/admin/komisi" }],
};
