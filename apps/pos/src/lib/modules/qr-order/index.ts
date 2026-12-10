import type { ModuleDefinition } from "@pos/ui/modules";
import { QR_ORDER_KEY } from "./rows.js";

/** Pesan lewat QR (MOD-04): orders guests send from a table's QR wait here for one tap. Every component loads lazily. */
export const qrOrderModule: ModuleDefinition = {
  id: QR_ORDER_KEY,
  slots: {
    "cashier.order_header": () => import("./header-chip.svelte"),
    "cashier.nav": () => import("./nav-item.svelte"),
    "cashier.bill_list": () => import("./pending-list.svelte"),
  },
};
