// Opens the one local database of the cashier device. Tables are the sync defaults plus the catalog and the staff.

import { DEFAULT_TABLES, type LocalStore, openIndexedDbStore } from "@pos/sync";
import { MODULE_TABLES } from "../modules/module-tables";
import { TABLES_TABLE } from "../modules/tables/rows";
import { CATALOG_TABLES } from "./catalog";
import { RECEIVABLES_TABLE } from "./customers";
import { DISCOUNT_PRESETS_TABLE } from "./discounts";
import { PAYMENT_METHODS_TABLE } from "./methods";
import { OPEN_ORDERS_TABLE } from "./openbill";
import { REFUNDS_TABLE } from "./refund";
import { STAFF_TABLE } from "./staff";

export const LOCAL_DB_NAME = "pos-local";
/**
 * Bump with the table list: 1 had no catalog tables, 2 had no staff table, 3 had no option groups or payment methods,
 * 4 had no open bills or refunds, 5 had no kasbon (receivables), 6 had no tables (module fnb.tables), 7 had no module switch or kitchen tickets (module fnb.kitchen), 8 had no loyalty program, promos or balances (module loyalty.promo), 9 had no online channels or incoming orders (module sales.online_orders), 10 had no QR orders (module fnb.qr_order), 12 had no ready-made discounts (PAR-02), 14 had no price-type tables (PAR-07), 15 had no unit setups (PAR-06), 16 had no online shop orders (PAR-18), 17 had no IMEI tables (PAR-20), 18 had no bundle table (PAR-17).
 */
export const LOCAL_DB_VERSION = 18;

/** `name` is only for the practice database of training mode (training.ts): the same tables, never the real data. */
export function openCashierStore(factory?: IDBFactory, name: string = LOCAL_DB_NAME): Promise<LocalStore> {
  return openIndexedDbStore({
    name,
    schemaVersion: LOCAL_DB_VERSION,
    tables: [
      ...DEFAULT_TABLES,
      ...CATALOG_TABLES,
      STAFF_TABLE,
      PAYMENT_METHODS_TABLE,
      DISCOUNT_PRESETS_TABLE,
      OPEN_ORDERS_TABLE,
      REFUNDS_TABLE,
      RECEIVABLES_TABLE,
      TABLES_TABLE,
      ...MODULE_TABLES,
    ],
    factory,
  });
}
