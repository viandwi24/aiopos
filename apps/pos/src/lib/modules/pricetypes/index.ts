import type { ModuleDefinition } from "@pos/ui/modules";
import { PRICE_TYPES_KEY } from "./rows.js";

/** Tipe pelanggan dan harga (PAR-07): one chip in the cart header while the customer on the cart has a type. Lazy. */
export const priceTypesModule: ModuleDefinition = {
  id: PRICE_TYPES_KEY,
  slots: {
    "cashier.order_header": () => import("./header.svelte"),
  },
};
