import type { ModuleDefinition } from "@pos/ui/modules";
import { COMMISSION_KEY } from "./rows.js";

/** Komisi staf (PAR-09): names the staff member who did a service line, under the cart line. Lazy. */
export const commissionModule: ModuleDefinition = {
  id: COMMISSION_KEY,
  slots: {
    "cashier.line_actions": () => import("./staff-picker.svelte"),
  },
};
