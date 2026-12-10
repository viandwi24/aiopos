import type { ModuleDefinition } from "@pos/ui/modules";
import { KITCHEN_KEY } from "./rows.js";

/** Layar dapur dan printer dapur (MOD-02). Components load lazily, only when the module is on. */
export const kitchenModule: ModuleDefinition = {
  id: KITCHEN_KEY,
  slots: {
    "cashier.nav": () => import("./nav-item.svelte"),
    "cashier.line_actions": () => import("./resend-line.svelte"),
  },
};
