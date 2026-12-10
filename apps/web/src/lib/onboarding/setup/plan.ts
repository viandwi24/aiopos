// Turns the answers and the real current state into an ordered list of plan items (spec "Jawaban menjadi pemasangan").
// Pure: no network. The executor (ONB-5) runs the items. The plan only suggests: it never contains an item that
// disables, archives or deletes anything, and it never writes a tax or fee value the owner did not type.
import { bpToPercent, percentToBp } from "../../settings/form.js";
import { inputDefault } from "./cards.js";
import { MODULE_SETUPS } from "./modules/index.js";
import { starterCategories } from "./starter.js";
import { defaultSelling, presetOf } from "./subtypes.js";
import type { BusinessSubtype, InlineInput, SellingWay } from "./types.js";
import type {
  CurrentState,
  InlineValue,
  PlanItem,
  ServiceOrderType,
  SetupAnswers,
  SetupPlan,
  TaxAnswer,
} from "./types-plan.js";

const MANAGED_KINDS = new Set(["cash", "manual", "receivable"]);

/** Starting answers. Nothing is answered for the owner; the tax step starts as "Tidak" with the current values only. */
export function emptyAnswers(current?: CurrentState, subtype: BusinessSubtype | null = null): SetupAnswers {
  return {
    subtype,
    confirmPresetChange: false,
    team: null,
    multiOutlet: false,
    selling: null,
    payments: current
      ? Object.fromEntries(
          current.paymentMethods.filter((p) => MANAGED_KINDS.has(p.kind)).map((p) => [p.code, p.active]),
        )
      : null,
    tax: {
      mode: "no",
      name: current && current.taxRateBp > 0 ? current.taxName : "",
      taxPercent: current && current.taxRateBp > 0 ? bpToPercent(current.taxRateBp) : "",
      servicePercent: current && current.serviceChargeBp > 0 ? bpToPercent(current.serviceChargeBp) : "",
      inclusive: null,
    },
    staff: { mode: null, created: [] },
    modules: {},
    categories: null,
    skipped: [],
  };
}

/**
 * "Pakai saran dan selesai": the default answer of every step for a shop kind (selling chips, starter categories).
 * Module cards are NOT answered here: a module only turns on after a visible "Ya" (use `defaultModuleAnswers` for the
 * cards the owner is shown, which starts preselected ones as "Ya" on screen).
 */
export function suggestedAnswers(subtype: BusinessSubtype, current: CurrentState): SetupAnswers {
  return { ...emptyAnswers(current, subtype), selling: defaultSelling(subtype) };
}

export interface TaxValidation {
  ok: boolean;
  /** Fields that hold text which is not a percentage. */
  errors: Partial<Record<"taxPercent" | "servicePercent", true>>;
  /** "Ya" without any number: the step cannot continue (the owner may choose "Atur nanti"). */
  needsNumber: boolean;
}

export function validateTax(tax: TaxAnswer): TaxValidation {
  if (tax.mode !== "yes") return { ok: true, errors: {}, needsNumber: false };
  const errors: TaxValidation["errors"] = {};
  if (tax.taxPercent.trim() !== "" && percentToBp(tax.taxPercent) === null) errors.taxPercent = true;
  if (tax.servicePercent.trim() !== "" && percentToBp(tax.servicePercent) === null)
    errors.servicePercent = true;
  const needsNumber = tax.taxPercent.trim() === "" && tax.servicePercent.trim() === "";
  return { ok: !needsNumber && Object.keys(errors).length === 0, errors, needsNumber };
}

/** "Toko Maju Jaya!" becomes "toko-maju-jaya" (a to z, digits, dashes; at most 40). Only a suggestion for the store address. */
export function normalizeSlug(text: string): string {
  return text
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 40)
    .replace(/-+$/g, "");
}

function serviceTypesOf(selling: SellingWay[]): ServiceOrderType[] {
  const out: ServiceOrderType[] = [];
  if (selling.includes("dine_in")) out.push("dine_in");
  if (selling.includes("takeaway")) out.push("takeaway");
  if (selling.includes("delivery_own") || selling.includes("delivery_apps")) out.push("delivery");
  return out;
}

/** A usable value of an inline input, or null when the card gives nothing to apply for it. */
function usable(
  input: InlineInput,
  value: InlineValue | undefined,
  current: CurrentState,
): InlineValue | null {
  let v = value ?? inputDefault(input);
  // The store address starts from the business name when the owner typed nothing.
  if (input.kind === "text" && input.derive === "slug_from_business_name" && (v === "" || v === undefined))
    v = current.businessName ?? "";
  switch (input.kind) {
    case "count": {
      if (typeof v !== "number" || !Number.isSafeInteger(v)) return null;
      return Math.min(input.max, Math.max(input.min, v));
    }
    case "checkbox":
      return v === true ? true : null;
    case "text": {
      if (typeof v !== "string") return null;
      const text =
        input.derive === "slug_from_business_name" ? normalizeSlug(v) : v.trim().slice(0, input.maxLength);
      return text === "" ? null : text;
    }
    case "multi": {
      if (!Array.isArray(v)) return null;
      const picked = [...new Set(v.filter((x) => input.options.includes(x)))];
      return picked.length === 0 ? null : picked;
    }
  }
}

export function buildPlan(answers: SetupAnswers, current: CurrentState): SetupPlan {
  const items: PlanItem[] = [];
  const skipped = new Set(answers.skipped);

  // 1. Preset: only when the kind derives another preset and the owner confirmed it.
  if (answers.subtype && answers.confirmPresetChange && presetOf(answers.subtype) !== current.preset) {
    items.push({ id: "preset", group: "cashier", kind: "preset", preset: presetOf(answers.subtype) });
  }

  // 2. Selling ways -> cashier settings. Only switches things on, never off.
  const tax = answers.tax;
  const taxActive = tax.mode === "yes" && !skipped.has("payments") && validateTax(tax).ok;
  const patch: { order_types_enabled?: boolean; service_order_types?: ServiceOrderType[] } = {};
  if (answers.selling && !skipped.has("selling")) {
    const wantsPicker = answers.selling.includes("dine_in") || answers.selling.length >= 2;
    if (wantsPicker && !current.orderTypesEnabled) patch.order_types_enabled = true;
    const serviceBp = taxActive ? percentToBp(tax.servicePercent) : null;
    if (serviceBp !== null && serviceBp > 0 && current.serviceOrderTypes.length === 0) {
      const types = serviceTypesOf(answers.selling);
      if (types.length > 0) patch.service_order_types = types;
    }
  }
  if (Object.keys(patch).length > 0)
    items.push({ id: "cashier_setting", group: "cashier", kind: "cashier_setting", patch });

  // 3. Payment methods. Only ever switched ON: a method the owner already has on is never turned off here (the wizard
  // "never removes"); QRIS is not switched here.
  if (answers.payments && !skipped.has("payments")) {
    const wanted = answers.payments;
    for (const p of current.paymentMethods) {
      if (!MANAGED_KINDS.has(p.kind) || !(p.code in wanted)) continue;
      const want = p.kind === "cash" ? true : wanted[p.code];
      if (!want || p.active) continue;
      items.push({
        id: `payment:${p.code}`,
        group: "payments",
        kind: "payment_method",
        code: p.code,
        active: true,
      });
    }
  }

  // 4. Tax and service charge: only numbers and names the owner typed, only fields that change.
  if (taxActive) {
    const t: {
      tax_rate_bp?: number;
      service_charge_bp?: number;
      tax_name?: string;
      tax_inclusive?: boolean;
    } = {};
    const taxBp = tax.taxPercent.trim() === "" ? null : percentToBp(tax.taxPercent);
    const serviceBp = tax.servicePercent.trim() === "" ? null : percentToBp(tax.servicePercent);
    if (taxBp !== null && taxBp !== current.taxRateBp) t.tax_rate_bp = taxBp;
    if (serviceBp !== null && serviceBp !== current.serviceChargeBp) t.service_charge_bp = serviceBp;
    const name = tax.name.trim().slice(0, 40);
    if (name !== "" && name !== current.taxName) t.tax_name = name;
    if (tax.inclusive !== null && tax.inclusive !== current.taxInclusive) t.tax_inclusive = tax.inclusive;
    if (Object.keys(t).length > 0)
      items.push({ id: "tax_fee", group: "payments", kind: "tax_fee", patch: t });
  }

  // 5 and 6. Modules the owner said "Ya" to, prerequisites first; then their small inputs.
  const known = new Map(current.modules.map((m) => [m.key, m]));
  const depsOf = (key: string): string[] => [
    ...new Set([...(known.get(key)?.depends_on ?? []), ...(MODULE_SETUPS[key]?.dependsOn ?? [])]),
  ];
  const yes = current.modules
    .filter((m) => !m.active && answers.modules[m.key]?.answer === "yes")
    .map((m) => m.key);
  const yesSet = new Set(yes);
  const pulledBy = new Map<string, string[]>();
  const order: string[] = [];
  const seen = new Set<string>();
  const visit = (key: string, origin: string) => {
    if (seen.has(key)) return;
    seen.add(key);
    for (const dep of depsOf(key)) {
      const mod = known.get(dep);
      if (!mod || mod.active) continue;
      if (!yesSet.has(dep)) pulledBy.set(dep, [...(pulledBy.get(dep) ?? []), origin]);
      visit(dep, origin);
    }
    order.push(key);
  };
  for (const key of yes) visit(key, key);
  for (const key of order) {
    items.push({
      id: `module:${key}`,
      group: "modules",
      kind: "module_enable",
      moduleKey: key,
      pulledBy: pulledBy.get(key) ?? [],
      needs: depsOf(key).filter((d) => known.has(d) && !known.get(d)?.active),
    });
    const setup = MODULE_SETUPS[key];
    if (!setup || !yesSet.has(key)) continue;
    for (const effect of setup.effects) {
      if (effect.kind !== "call") continue;
      const values: Record<string, InlineValue> = {};
      let complete = true;
      for (const id of effect.from) {
        const input = setup.inline?.find((i) => i.id === id);
        const v = input ? usable(input, answers.modules[key]?.inputs[id], current) : null;
        if (v === null) complete = false;
        else values[id] = v;
      }
      if (complete)
        items.push({
          id: `input:${key}:${effect.op}`,
          group: "modules",
          kind: "module_input",
          moduleKey: key,
          op: effect.op,
          values,
        });
    }
  }

  // 7. Starter categories: names the owner kept, minus names that already exist (any case).
  const existing = new Set(current.categories.map((c) => c.trim().toLowerCase()));
  const wanted =
    answers.categories ?? starterCategories(answers.subtype).map((name) => ({ name, enabled: true }));
  for (const c of wanted) {
    const name = c.name.replace(/\s+/g, " ").trim();
    const key = name.toLowerCase();
    if (!c.enabled || name === "" || existing.has(key)) continue;
    existing.add(key);
    items.push({ id: `category:${key}`, group: "starter", kind: "category", name });
  }

  // Cashiers made in step 5: listed for the summary, nothing to run.
  for (const s of answers.staff.created) {
    items.push({
      id: `staff:${s.id}`,
      group: "staff",
      kind: "staff",
      staffId: s.id,
      name: s.name,
      alreadyCreated: true,
    });
  }

  return { items, modulesToEnable: order };
}
