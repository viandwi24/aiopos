import type { ModuleDefinition } from "@pos/ui/modules";
import { BUNDLES_KEY } from "./rows.js";

/** Paket (PAR-17): shows what a bundle holds under its cart line and on the receipt. Selling needs no module code. Lazy. */
export const bundlesModule: ModuleDefinition = {
  id: BUNDLES_KEY,
  slots: {
    "cashier.line_actions": () => import("./bundle-contents.svelte"),
  },
};
