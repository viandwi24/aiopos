import type { PlanItem } from "../../types-plan.js";
import type { ApplyApi } from "../types.js";
import { fail, ok } from "./shared.js";

export async function runModuleEnable(item: Extract<PlanItem, { kind: "module_enable" }>, api: ApplyApi) {
  const r = await api.enableModule(item.moduleKey);
  return r.ok ? ok(item.id) : fail(item.id, r);
}
