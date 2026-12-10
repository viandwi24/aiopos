import type { PlanItem } from "../../types-plan.js";
import type { ApplyApi } from "../types.js";
import { fail, failed, ok, skipped } from "./shared.js";

const isBp = (n: unknown): n is number =>
  typeof n === "number" && Number.isSafeInteger(n) && n >= 0 && n <= 10000;

/**
 * Tax and service charge: only values the planner took from numbers the owner typed (already basis points, made by
 * `percentToBp`). An item without any value makes no call; a value out of range is refused here, never clamped.
 */
export async function runTaxFee(item: Extract<PlanItem, { kind: "tax_fee" }>, api: ApplyApi) {
  const p = item.patch;
  const patch: Parameters<ApplyApi["patchSettings"]>[0] = {};
  if (p.tax_rate_bp !== undefined) {
    if (!isBp(p.tax_rate_bp)) return failed(item.id, "invalid_rate");
    patch.tax_rate_bp = p.tax_rate_bp;
  }
  if (p.service_charge_bp !== undefined) {
    if (!isBp(p.service_charge_bp)) return failed(item.id, "invalid_rate");
    patch.service_charge_bp = p.service_charge_bp;
  }
  if (p.tax_name !== undefined) patch.tax_name = p.tax_name;
  if (p.tax_inclusive !== undefined) patch.tax_inclusive = p.tax_inclusive;
  if (Object.keys(patch).length === 0) return skipped(item.id, "nothing_to_change");
  const r = await api.patchSettings(patch);
  return r.ok ? ok(item.id) : fail(item.id, r);
}
