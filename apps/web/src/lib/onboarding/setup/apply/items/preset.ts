import type { PlanItem } from "../../types-plan.js";
import type { ApplyApi } from "../types.js";
import { fail, ok } from "./shared.js";

export async function runPreset(item: Extract<PlanItem, { kind: "preset" }>, api: ApplyApi) {
  const r = await api.setPreset(item.preset);
  return r.ok ? ok(item.id) : fail(item.id, r);
}
