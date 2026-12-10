// Runs the plan of the quick-setup wizard (CORE-37, ONB-5): item after item, in plan order, one failure never stops the
// rest. Only endpoints that exist; no retry loops here (the wizard's "Coba lagi" calls again with `only`).
// Nothing is logged: not a body, not a PIN, not a message.
import type { PlanItem, SetupPlan } from "../types-plan.js";
import { runCashierSetting } from "./items/cashier-setting.js";
import { runCategory } from "./items/category.js";
import { runModuleEnable } from "./items/module-enable.js";
import { runModuleInput } from "./items/module-input.js";
import { runPaymentMethod } from "./items/payment-method.js";
import { runPreset } from "./items/preset.js";
import { failed } from "./items/shared.js";
import { runStaff } from "./items/staff.js";
import { runTaxFee } from "./items/tax-fee.js";
import type { ApplyApi } from "./types.js";

export type ItemResult = { id: string; status: "ok" | "skipped" | "failed"; code?: string };
export type { ApplyApi } from "./types.js";

async function run(item: PlanItem, api: ApplyApi): Promise<ItemResult> {
  switch (item.kind) {
    case "preset":
      return runPreset(item, api);
    case "cashier_setting":
      return runCashierSetting(item, api);
    case "payment_method":
      return runPaymentMethod(item, api);
    case "tax_fee":
      return runTaxFee(item, api);
    case "module_enable":
      return runModuleEnable(item, api);
    case "module_input":
      return runModuleInput(item, api);
    case "category":
      return runCategory(item, api);
    case "staff":
      return runStaff(item);
  }
}

export async function applyPlan(
  plan: SetupPlan,
  opts: { onItem?: (r: ItemResult) => void; only?: string[]; api?: ApplyApi } = {},
): Promise<ItemResult[]> {
  const api = opts.api ?? (await import("./api.js")).realApi();
  const only = opts.only ? new Set(opts.only) : null;
  // Modules that must not be switched on or filled because a prerequisite failed.
  const blocked = new Set<string>();
  const results: ItemResult[] = [];

  for (const item of plan.items) {
    const wanted = !only || only.has(item.id);
    let result: ItemResult | null = null;
    if (
      item.kind === "module_enable" &&
      (blocked.has(item.moduleKey) || item.needs?.some((d) => blocked.has(d)))
    ) {
      blocked.add(item.moduleKey);
      result = failed(item.id, "prerequisite_failed");
    } else if (item.kind === "module_input" && blocked.has(item.moduleKey)) {
      result = failed(item.id, "module_not_enabled");
    }
    if (!wanted) continue;
    if (!result) {
      try {
        result = await run(item, api);
      } catch {
        result = failed(item.id, "unexpected");
      }
    }
    if (item.kind === "module_enable" && result.status === "failed") {
      blocked.add(item.moduleKey);
      for (const dependent of item.pulledBy) blocked.add(dependent);
    }
    results.push(result);
    opts.onItem?.(result);
  }
  return results;
}
