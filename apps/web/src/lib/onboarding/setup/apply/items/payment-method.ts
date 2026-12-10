import type { PlanItem } from "../../types-plan.js";
import type { ApplyApi } from "../types.js";
import { fail, ok, skipped } from "./shared.js";

/** Cash and QRIS are never switched off by the wizard, whatever the plan says. */
const KEEP_ON = new Set(["cash", "qris"]);

export async function runPaymentMethod(item: Extract<PlanItem, { kind: "payment_method" }>, api: ApplyApi) {
  if (!item.active && KEEP_ON.has(item.code)) return skipped(item.id, "kept_on");
  const r = await api.setPaymentMethod(item.code, item.active);
  return r.ok ? ok(item.id) : fail(item.id, r);
}
