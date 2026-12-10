import type { PlanItem } from "../../types-plan.js";
import type { ApplyApi } from "../types.js";
import { fail, ok, skipped } from "./shared.js";

/** PATCH /settings with only the cashier columns of the item; nothing to change means no call. */
export async function runCashierSetting(item: Extract<PlanItem, { kind: "cashier_setting" }>, api: ApplyApi) {
  const patch: Parameters<ApplyApi["patchSettings"]>[0] = {};
  if (item.patch.order_types_enabled !== undefined)
    patch.order_types_enabled = item.patch.order_types_enabled;
  if (item.patch.service_order_types !== undefined)
    patch.service_order_types = item.patch.service_order_types;
  if (Object.keys(patch).length === 0) return skipped(item.id, "nothing_to_change");
  const r = await api.patchSettings(patch);
  return r.ok ? ok(item.id) : fail(item.id, r);
}
