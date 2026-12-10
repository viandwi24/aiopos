import { uuidv7 } from "../../../../ids.js";
import type { PlanItem } from "../../types-plan.js";
import type { ApplyApi, ApplyResult } from "../types.js";
import { skipped } from "./shared.js";

/** Staff of step 5 are made when the owner taps add, so the plan item has nothing to run. */
export function runStaff(item: Extract<PlanItem, { kind: "staff" }>) {
  return skipped(item.id, "already_created");
}

/**
 * Step 5 of the wizard: one cashier. The PIN goes out in this one request and is not kept: not returned, not logged,
 * not in the progress answers. The caller keeps only `{ id, name }`. `id` is the stable id of this attempt: a retry
 * after a lost response passes the same one, so it can never make a second cashier.
 */
export async function createCashier(
  api: ApplyApi,
  input: { name: string; pin: string; id?: string },
): Promise<ApplyResult<{ id: string; name: string }>> {
  const id = input.id ?? uuidv7();
  const name = input.name.replace(/\s+/g, " ").trim();
  const r = await api.createStaff({
    id,
    display_name: name,
    role: "cashier",
    pin: input.pin,
    all_outlets: true,
  });
  return r.ok ? { ok: true, data: { id, name } } : r;
}
