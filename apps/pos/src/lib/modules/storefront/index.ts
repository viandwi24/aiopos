import type { ModuleDefinition } from "@pos/ui/modules";
import { STOREFRONT_KEY } from "./rows.js";

/** Toko online (PAR-18): confirmed shop orders wait in the open-bill list for the cashier. Every component loads lazily. */
export const storefrontModule: ModuleDefinition = {
  id: STOREFRONT_KEY,
  slots: {
    "cashier.bill_list": () => import("./pending-list.svelte"),
  },
};
