import type { ModuleDefinition } from "@pos/ui/modules";
import { IMEI_KEY } from "./rows.js";

/** IMEI dan nomor seri (PAR-20): picks the numbers of a serialized line at the till, below the line. Lazy. */
export const imeiModule: ModuleDefinition = {
  id: IMEI_KEY,
  slots: {
    "cashier.line_actions": () => import("./serial-picker.svelte"),
  },
};
