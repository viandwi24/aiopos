import type { ModuleDefinition } from "@pos/ui/modules";

/** Module fnb.tables (MOD-01): floor plan, table of a bill, move and join. Every component loads lazily. */
export const tablesModule: ModuleDefinition = {
  id: "fnb.tables",
  slots: {
    "cashier.order_header": () => import("./table-badge.svelte"),
    "cashier.order_actions": () => import("./move-table-button.svelte"),
    "cashier.nav": () => import("./tables-nav-item.svelte"),
  },
};
