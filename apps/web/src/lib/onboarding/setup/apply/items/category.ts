import type { PlanItem } from "../../types-plan.js";
import { idFor } from "../ids.js";
import type { ApplyApi } from "../types.js";
import { fail, key, ok, skipped } from "./shared.js";

/** A name that exists (any case, archived too) is skipped, so a re-run never doubles a category. */
export async function runCategory(item: Extract<PlanItem, { kind: "category" }>, api: ApplyApi) {
  const names = await api.categoryNames();
  if (!names.ok) return fail(item.id, names);
  if (names.data.some((n) => key(n) === key(item.name))) return skipped(item.id, "exists");
  const r = await api.createCategory(idFor(item.id), item.name);
  return r.ok ? ok(item.id) : fail(item.id, r);
}
