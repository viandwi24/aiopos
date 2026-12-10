import type { ModuleDefinition } from "@pos/ui/modules";
import { LOYALTY_KEY } from "./rows.js";

/** Loyalti dan promo (MOD-05): points and tier in the cart header, a promo in one tap, points at payment. Lazy. */
export const loyaltyModule: ModuleDefinition = {
  id: LOYALTY_KEY,
  slots: {
    "cashier.order_header": () => import("./header.svelte"),
    "cashier.payment_panel": () => import("./redeem-panel.svelte"),
  },
};
