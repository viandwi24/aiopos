// Changes from the server for entities that belong to modules (and to the module switch itself). apply.ts of
// the cashier calls this for every entity it does not know. A module adds its entities in `appliers`.

import type { Change, LocalStore, Row } from "@pos/sync";
import { MODULES_TABLE, moduleRow } from "./active";
import { applyAttendanceChange } from "./attendance/rows";
import { applyBundlesChange } from "./bundles/rows";
import { applyImeiChange } from "./imei/rows";
import { applyKitchenChange } from "./kitchen/rows";
import { applyLoyaltyChange } from "./loyalty/rows";
import { applyOnlineChange } from "./online/rows";
import { applyPriceTypesChange } from "./pricetypes/rows";
import { applyQrOrderChange } from "./qr-order/rows";
import { applyStorefrontChange } from "./storefront/rows";
import { applyUnitsChange } from "./units/rows";

export type Data = Record<string, unknown>;
export type Put = (table: string, row: Row) => void;

/** "unknown": not an entity of a module, "bad": a malformed row (skipped), "ok": applied. */
export type ModuleApply = "unknown" | "bad" | "ok";

export async function applyModuleChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: Put,
): Promise<ModuleApply> {
  if (c.entity === "business_module") {
    // A module that was switched off arrives as archive: its slots go away, its data stays.
    if (c.op === "archive") {
      put(MODULES_TABLE, {
        ...((await store.get(MODULES_TABLE, id)) ?? { id, key: "" }),
        id,
        archived_at: stamp,
      });
      return "ok";
    }
    const row = data && moduleRow(id, data);
    if (!row) return "bad";
    put(MODULES_TABLE, row);
    return "ok";
  }
  const kitchen = await applyKitchenChange(store, c, id, data, stamp, put);
  if (kitchen !== "unknown") return kitchen;
  const loyalty = await applyLoyaltyChange(store, c, id, data, stamp, put);
  if (loyalty !== "unknown") return loyalty;
  const online = await applyOnlineChange(store, c, id, data, stamp, put);
  if (online !== "unknown") return online;
  const qr = await applyQrOrderChange(store, c, id, data, stamp, put);
  if (qr !== "unknown") return qr;
  const priceTypes = await applyPriceTypesChange(store, c, id, data, stamp, put);
  if (priceTypes !== "unknown") return priceTypes;
  const storefront = await applyStorefrontChange(store, c, id, data, stamp, put);
  if (storefront !== "unknown") return storefront;
  const units = await applyUnitsChange(store, c, id, data, stamp, put);
  if (units !== "unknown") return units;
  const bundles = await applyBundlesChange(store, c, id, data, stamp, put);
  if (bundles !== "unknown") return bundles;
  const imei = await applyImeiChange(store, c, id, data, stamp, put);
  if (imei !== "unknown") return imei;
  return applyAttendanceChange(store, c, id, data, stamp, put);
}
