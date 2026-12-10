// Modules this app ships. Which ones are on for a business comes from `business_modules` (via sync) and is
// set with `registry.setActive(ids)`; until then every slot is empty. See docs/architecture/module-system.md.
import { ModuleRegistry } from "@pos/ui/modules";
import { attendanceModule } from "./attendance/index.js";
import { bundlesModule } from "./bundles/index.js";
import { commissionModule } from "./commission/index.js";
import { exampleModule } from "./example/index.js";
import { imeiModule } from "./imei/index.js";
import { kitchenModule } from "./kitchen/index.js";
import { loyaltyModule } from "./loyalty/index.js";
import { onlineModule } from "./online/index.js";
import { priceTypesModule } from "./pricetypes/index.js";
import { qrOrderModule } from "./qr-order/index.js";
import { storefrontModule } from "./storefront/index.js";
import { tablesModule } from "./tables/index.js";
import { unitsModule } from "./units/index.js";

export const registry = new ModuleRegistry([
  exampleModule,
  kitchenModule,
  tablesModule,
  loyaltyModule,
  onlineModule,
  qrOrderModule,
  attendanceModule,
  unitsModule,
  imeiModule,
  bundlesModule,
  commissionModule,
  priceTypesModule,
  storefrontModule,
]);
