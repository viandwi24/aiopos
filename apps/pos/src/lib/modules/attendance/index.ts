import type { ModuleDefinition } from "@pos/ui/modules";
import { ATTENDANCE_KEY } from "./rows.js";

/** Absensi dan jadwal (MOD-08). The component loads lazily, only when the module is on; it opens the screen in module-screens. */
export const attendanceModule: ModuleDefinition = {
  id: ATTENDANCE_KEY,
  slots: {
    "cashier.nav": () => import("./nav-item.svelte"),
  },
};
