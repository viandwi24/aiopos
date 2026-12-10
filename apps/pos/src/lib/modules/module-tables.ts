// Local tables of the modules this app ships. Add a module's tables here and raise LOCAL_DB_VERSION in
// cashier/store.ts, because IndexedDB creates tables only on an upgrade.
import { MODULES_TABLE } from "./active";
import { ATTENDANCE_TABLES } from "./attendance/rows";
import { BUNDLES_TABLES } from "./bundles/rows";
import { IMEI_TABLES } from "./imei/rows";
import { KITCHEN_TABLES } from "./kitchen/rows";
import { LOYALTY_TABLES } from "./loyalty/rows";
import { ONLINE_TABLES } from "./online/rows";
import { PRICE_TYPE_TABLES } from "./pricetypes/rows";
import { QR_TABLES } from "./qr-order/rows";
import { STOREFRONT_TABLES } from "./storefront/rows";
import { UNITS_TABLES } from "./units/rows";

export const MODULE_TABLES: string[] = [
  MODULES_TABLE,
  ...KITCHEN_TABLES,
  ...LOYALTY_TABLES,
  ...ONLINE_TABLES,
  ...QR_TABLES,
  ...ATTENDANCE_TABLES,
  ...PRICE_TYPE_TABLES,
  ...UNITS_TABLES,
  ...IMEI_TABLES,
  ...BUNDLES_TABLES,
  ...STOREFRONT_TABLES,
];

/**
 * Raise this by one whenever a module (or the module switch) adds a synced entity or local table. A tablet that is
 * already paired then downloads the snapshot once more (sync/runner.ts), because a pull only brings changes after
 * its cursor and the new tables would stay empty. 1 = before modules; 2 = module switch, tables, kitchen, loyalty; 3 = online orders (channels, incoming orders); 4 = QR orders (fnb_qr_order); 5 = attendance (staff_attendance_status, staff_attendance_settings); 6 = price types (PAR-07: price_type, price_type_price, price_type_customer); 7 = units (PAR-06: variant_units); 8 = online shop orders (PAR-18: storefront_order). 9 = IMEI and serial numbers (PAR-20: imei_variant, imei_unit). 10 = bundle contents (PAR-17: bundle).
 */
export const MODULE_DATA_VERSION = 10;
