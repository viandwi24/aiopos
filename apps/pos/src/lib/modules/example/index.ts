import type { ModuleDefinition } from "@pos/ui/modules";

/** Shows how a module plugs in: one lazy component in one slot. Copy this for a real module. */
export const exampleModule: ModuleDefinition = {
  id: "example.note",
  slots: { "cashier.order_header": () => import("./example-badge.svelte") },
};
