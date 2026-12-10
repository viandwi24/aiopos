// Words and grouping of the summary step (spec step 7): every plan item becomes one readable row. Pure, tested.
import { messages } from "#lib";
import { fill } from "../../catalog/text.js";
import { moduleInfo } from "../../platform/summary.js";
import { bpToPercent } from "../../settings/form.js";
import type { ItemResult } from "./apply/executor.js";
import type { CurrentState, PlanGroup, PlanItem, SetupPlan } from "./types-plan.js";

const t = messages.setupUi.summary;

export interface Row {
  id: string;
  text: string;
  /** A second small line, e.g. "ikut dinyalakan karena Pesan lewat QR". */
  note?: string;
  item: PlanItem;
}

export interface Group {
  id: PlanGroup;
  title: string;
  rows: Row[];
}

const GROUP_ORDER: PlanGroup[] = ["cashier", "payments", "modules", "starter"];
const PRESET_NAMES: Record<string, string> = {
  fnb: messages.onboarding.business.types.fnb.label,
  retail: messages.onboarding.business.types.retail.label,
  service: messages.onboarding.business.types.service.label,
  other: messages.onboarding.business.types.other.label,
};

function moduleName(current: CurrentState, key: string): string {
  return moduleInfo(key, current.modules.find((m) => m.key === key)?.name).name;
}

function methodName(current: CurrentState, code: string): string {
  return current.paymentMethods.find((p) => p.code === code)?.name ?? code;
}

/** One row of the summary for a plan item. */
export function describeItem(item: PlanItem, current: CurrentState): Row {
  const base = { id: item.id, item };
  switch (item.kind) {
    case "preset":
      return { ...base, text: fill(t.preset, { name: PRESET_NAMES[item.preset] ?? item.preset }) };
    case "cashier_setting": {
      const parts: string[] = [];
      if (item.patch.order_types_enabled) parts.push(t.orderTypes);
      if (item.patch.service_order_types)
        parts.push(
          fill(t.serviceTypes, { types: item.patch.service_order_types.map((x) => t.selling[x]).join(", ") }),
        );
      return { ...base, text: parts.join(". ") };
    }
    case "payment_method":
      return {
        ...base,
        text: fill(item.active ? t.methodOn : t.methodOff, { name: methodName(current, item.code) }),
      };
    case "tax_fee": {
      const p = item.patch;
      const parts: string[] = [];
      if (p.tax_rate_bp !== undefined)
        parts.push(
          fill(t.taxRate, { name: p.tax_name ?? current.taxName, value: bpToPercent(p.tax_rate_bp) }),
        );
      else if (p.tax_name !== undefined) parts.push(fill(t.taxName, { name: p.tax_name }));
      if (p.service_charge_bp !== undefined)
        parts.push(fill(t.serviceRate, { value: bpToPercent(p.service_charge_bp) }));
      if (p.tax_inclusive !== undefined) parts.push(p.tax_inclusive ? t.taxInclusive : t.taxExclusive);
      return { ...base, text: parts.join(". ") };
    }
    case "module_enable":
      return {
        ...base,
        text: fill(t.moduleOn, { name: moduleName(current, item.moduleKey) }),
        note:
          item.pulledBy.length > 0
            ? fill(t.pulledBy, { names: item.pulledBy.map((k) => moduleName(current, k)).join(", ") })
            : undefined,
      };
    case "module_input": {
      const name = moduleName(current, item.moduleKey);
      if (item.op === "fnb.tables.bulk_create")
        return { ...base, text: fill(t.tables, { n: String(item.values.count) }) };
      if (item.op === "online.default_channels") return { ...base, text: t.channels };
      if (item.op === "pricetypes.create_named") {
        const names = Array.isArray(item.values.names) ? item.values.names.join(", ") : "";
        return { ...base, text: fill(t.priceTypes, { names }) };
      }
      return { ...base, text: fill(t.inputGeneric, { name }) };
    }
    case "category":
      return { ...base, text: fill(t.categoryKeep, { name: item.name }) };
    case "staff":
      return { ...base, text: fill(t.staffMade, { name: item.name }) };
  }
}

/** Rows grouped as in the spec ("Pengaturan kasir", "Metode bayar", "Modul", "Data awal"); empty groups are left out. */
export function groupRows(plan: SetupPlan, current: CurrentState): Group[] {
  const rows = plan.items
    // The category group is drawn from the answers (rename, drop), not from these rows.
    .filter((i) => i.kind !== "category" && i.kind !== "staff")
    .map((i) => describeItem(i, current))
    .filter((r) => r.text !== "");
  return GROUP_ORDER.flatMap((id) => {
    const inGroup = rows.filter((r) => r.item.group === id);
    return inGroup.length > 0 ? [{ id, title: t.groups[id], rows: inGroup }] : [];
  });
}

/** The sentence for a code of a failed item. */
export function failureText(code: string | undefined): string {
  const known = t.codes as Record<string, string>;
  return known[code ?? ""] ?? t.codes.fallback;
}

/** Plain status of an item from the executor's results ("waiting" before its turn). */
export function statusOf(
  id: string,
  results: ReadonlyMap<string, ItemResult>,
): "waiting" | "ok" | "skipped" | "failed" {
  return results.get(id)?.status ?? "waiting";
}
