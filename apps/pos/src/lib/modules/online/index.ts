import type { ModuleDefinition } from "@pos/ui/modules";
import { ONLINE_KEY } from "./rows.js";

/** Pesanan online (MOD-06): the channel of an order, its price list and payment method, incoming orders. Every component loads lazily. */
export const onlineModule: ModuleDefinition = {
  id: ONLINE_KEY,
  slots: {
    "cashier.order_header": () => import("./channel-chip.svelte"),
    "cashier.payment_panel": () => import("./channel-pay-button.svelte"),
    "cashier.nav": () => import("./inbox-nav-item.svelte"),
  },
};
