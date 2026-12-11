// One ModuleSetup per registered module (apps/api/cmd/api/modules.go). A module of the server without an entry here
// becomes a generic card (cards.ts); a key in GENERIC_MODULES is a deliberate "generic" with its reason.
import type { ModuleSetup } from "../types.js";
import { crmBroadcastSetup } from "./crm-broadcast.js";
import { financeAccountingSetup } from "./finance-accounting.js";
import { fnbKitchenSetup } from "./fnb-kitchen.js";
import { fnbQrOrderSetup } from "./fnb-qr-order.js";
import { fnbRecipesSetup } from "./fnb-recipes.js";
import { fnbTablesSetup } from "./fnb-tables.js";
import { insightsDailyTallySetup } from "./insights-daily-tally.js";
import { inventoryPurchasingSetup } from "./inventory-purchasing.js";
import { loyaltyPromoSetup } from "./loyalty-promo.js";
import { retailBundlesSetup } from "./retail-bundles.js";
import { retailImeiSetup } from "./retail-imei.js";
import { retailPriceTypesSetup } from "./retail-price-types.js";
import { retailUnitsSetup } from "./retail-units.js";
import { salesMarketplaceSetup } from "./sales-marketplace.js";
import { salesOnlineOrdersSetup } from "./sales-online-orders.js";
import { salesStorefrontSetup } from "./sales-storefront.js";
import { staffAttendanceSetup } from "./staff-attendance.js";
import { staffCommissionSetup } from "./staff-commission.js";

export const MODULE_SETUPS: Record<string, ModuleSetup> = Object.fromEntries(
  [
    fnbTablesSetup,
    fnbKitchenSetup,
    fnbQrOrderSetup,
    fnbRecipesSetup,
    inventoryPurchasingSetup,
    financeAccountingSetup,
    loyaltyPromoSetup,
    crmBroadcastSetup,
    salesOnlineOrdersSetup,
    salesMarketplaceSetup,
    salesStorefrontSetup,
    staffAttendanceSetup,
    staffCommissionSetup,
    retailPriceTypesSetup,
    retailUnitsSetup,
    retailImeiSetup,
    retailBundlesSetup,
    insightsDailyTallySetup,
  ].map((s) => [s.key, s]),
);

/** Modules that deliberately use the generic card, with the reason. */
export const GENERIC_MODULES: Record<string, string> = {
  "example.note": "Example module of the module system; not a real feature of a shop.",
  "payments.piti_own":
    "Needs the owner's own Piti account and keys; it is set up at Pembayaran digital (CORE-38), never as a wizard card.",
};
