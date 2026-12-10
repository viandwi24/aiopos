import { fitMapOf } from "../fit.js";
import type { ModuleSetup } from "../types.js";

export const staffAttendanceSetup: ModuleSetup = {
  key: "staff.attendance",
  group: "team",
  questionKey: "setup.modules.staff_attendance.question",
  descriptionKey: "setup.modules.staff_attendance.description",
  illustration: "module-staff-attendance",
  weight: 120,
  fit: fitMapOf("staff.attendance"),
  triggers: { team: ["small", "large"] },
  dependsOn: [],
  effects: [{ kind: "enable_module" }],
};
