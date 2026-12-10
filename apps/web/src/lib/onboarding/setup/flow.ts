// The rules of moving through the wizard (CORE-37, ONB-3): which steps exist, what a step needs before "Lanjut",
// the starting answers of a step, "Pakai saran dan selesai", and the cancelable plan of the summary.
// Pure functions, no Svelte and no network, so they are tested with `bun test`.
import { defaultModuleAnswers, pickCards } from "./cards.js";
import { MODULE_SETUPS } from "./modules/index.js";
import { STEP_ORDER } from "./persist.js";
import { buildPlan, suggestedAnswers, validateTax } from "./plan.js";
import { starterCategories } from "./starter.js";
import { defaultSelling, presetOf } from "./subtypes.js";
import type { CurrentState, ModuleAnswer, PlanItem, SetupAnswers, SetupPlan, StepKey } from "./types-plan.js";

export interface Powers {
  /** `staff.manage`: without it the staff step is not shown. */
  staff: boolean;
  /** `module.manage`: without it the module step is not shown. */
  modules: boolean;
}

/** The steps this person can use, in order. The summary and the last screen are always there. */
export function visibleSteps(powers: Powers): StepKey[] {
  return STEP_ORDER.filter((s) => (s === "staff" ? powers.staff : s === "modules" ? powers.modules : true));
}

export type StepError = "typeRequired" | "presetUndecided" | "taxNumber" | "taxFormat";

/** True when the chosen kind derives another preset than the business has now. */
export function presetDiffers(answers: SetupAnswers, current: CurrentState): boolean {
  return answers.subtype !== null && presetOf(answers.subtype) !== current.preset;
}

/** What "Lanjut" still needs, or null. "Lewati langkah ini" never needs anything. */
export function stepError(
  step: StepKey,
  answers: SetupAnswers,
  current: CurrentState,
  presetDecided: boolean,
): StepError | null {
  if (step === "type") {
    if (answers.subtype === null) return "typeRequired";
    if (presetDiffers(answers, current) && !presetDecided) return "presetUndecided";
  }
  if (step === "payments") {
    const check = validateTax(answers.tax);
    if (check.needsNumber) return "taxNumber";
    if (!check.ok) return "taxFormat";
  }
  return null;
}

/** Answers a step starts with when it is first shown; nothing already answered is replaced. */
export function enterStep(step: StepKey, answers: SetupAnswers, current: CurrentState): SetupAnswers {
  switch (step) {
    case "scale":
      return answers.team === null ? { ...answers, team: "solo" } : answers;
    case "selling":
      return answers.selling === null && answers.subtype
        ? { ...answers, selling: defaultSelling(answers.subtype) }
        : answers;
    case "staff": {
      if (answers.staff.mode !== null) return answers;
      return {
        ...answers,
        staff: { ...answers.staff, mode: answers.staff.created.length > 0 ? "team" : "solo" },
      };
    }
    case "modules": {
      // Only cards the owner will see are answered for them; a card folded into "Modul lain" never starts as Ya.
      const wanted = defaultModuleAnswers(pickCards(answers, current.modules).main);
      const modules: Record<string, ModuleAnswer> = { ...wanted, ...answers.modules };
      return Object.keys(modules).length === Object.keys(answers.modules).length
        ? answers
        : { ...answers, modules };
    }
    case "summary":
      return answers.categories === null
        ? {
            ...answers,
            categories: starterCategories(answers.subtype).map((name) => ({ name, enabled: true })),
          }
        : answers;
    default:
      return answers;
  }
}

/**
 * "Pakai saran dan selesai": the default of every step for the chosen kind. What the owner already did stays
 * (team size, cashiers created, the answer about the preset). No module is answered on the owner's behalf.
 */
export function quickAnswers(answers: SetupAnswers, current: CurrentState): SetupAnswers {
  if (answers.subtype === null) return answers;
  const suggested = suggestedAnswers(answers.subtype, current);
  return {
    ...suggested,
    confirmPresetChange: answers.confirmPresetChange,
    team: answers.team ?? "solo",
    multiOutlet: answers.multiOutlet,
    staff: answers.staff.mode === null ? { mode: "solo", created: answers.staff.created } : answers.staff,
    categories: starterCategories(answers.subtype).map((name) => ({ name, enabled: true })),
    skipped: [],
  };
}

// ---- The summary: a plan the owner can cancel item by item ----

function depsMap(current: CurrentState): Map<string, string[]> {
  const out = new Map<string, string[]>();
  for (const m of current.modules) {
    out.set(m.key, [...new Set([...(m.depends_on ?? []), ...(MODULE_SETUPS[m.key]?.dependsOn ?? [])])]);
  }
  return out;
}

const moduleOf = (item: PlanItem): string | null =>
  item.kind === "module_enable" || item.kind === "module_input" ? item.moduleKey : null;

/** Keys of the modules whose prerequisites include `key`, directly or not, among `keys`. */
function dependents(key: string, keys: string[], deps: Map<string, string[]>): Set<string> {
  const out = new Set<string>();
  const walk = (k: string) => {
    for (const other of keys) {
      if (out.has(other) || other === key) continue;
      if ((deps.get(other) ?? []).includes(k)) {
        out.add(other);
        walk(other);
      }
    }
  };
  walk(key);
  return out;
}

function prerequisites(key: string, keys: string[], deps: Map<string, string[]>): Set<string> {
  const out = new Set<string>();
  const walk = (k: string) => {
    for (const d of deps.get(k) ?? []) {
      if (!keys.includes(d) || out.has(d)) continue;
      out.add(d);
      walk(d);
    }
  };
  walk(key);
  return out;
}

/** The full plan for these answers (nothing cancelled): used to list every row of the summary. */
export function fullPlan(answers: SetupAnswers, current: CurrentState): SetupPlan {
  return buildPlan(answers, current);
}

/** Ticks or unticks one row. A module drags the modules that need it (off) or the ones it needs (on). */
export function toggleItem(
  plan: SetupPlan,
  current: CurrentState,
  excluded: string[],
  id: string,
  include: boolean,
): string[] {
  const item = plan.items.find((i) => i.id === id);
  if (!item) return excluded;
  const set = new Set(excluded);
  const key = moduleOf(item);
  if (key === null) {
    if (include) set.delete(id);
    else set.add(id);
    return [...set];
  }
  if (item.kind === "module_input") {
    const own = plan.items.find((i) => i.kind === "module_enable" && i.moduleKey === key);
    if (include && own && set.has(own.id)) return excluded;
    if (include) set.delete(id);
    else set.add(id);
    return [...set];
  }
  const deps = depsMap(current);
  const keys = plan.items.flatMap((i) => (i.kind === "module_enable" ? [i.moduleKey] : []));
  const affected = include ? prerequisites(key, keys, deps) : dependents(key, keys, deps);
  affected.add(key);
  for (const i of plan.items) {
    const k = moduleOf(i);
    if (k === null || !affected.has(k)) continue;
    if (include) set.delete(i.id);
    else set.add(i.id);
  }
  return [...set];
}

/** The plan to run: cancelled rows removed, a module never kept without what it needs, staff rows left out (already made). */
export function effectivePlan(answers: SetupAnswers, current: CurrentState, excluded: string[]): SetupPlan {
  const full = buildPlan(answers, current);
  const skip = new Set(excluded);
  const deps = depsMap(current);
  const active = new Set(current.modules.filter((m) => m.active).map((m) => m.key));
  const kept = new Set(
    full.items.flatMap((i) => (i.kind === "module_enable" && !skip.has(i.id) ? [i.moduleKey] : [])),
  );
  // Drop a module whose prerequisite is neither on already nor kept (repeat until stable).
  let changed = true;
  while (changed) {
    changed = false;
    for (const k of [...kept]) {
      if ((deps.get(k) ?? []).some((d) => !active.has(d) && !kept.has(d))) {
        kept.delete(k);
        changed = true;
      }
    }
  }
  const items = full.items.filter((i) => {
    if (i.kind === "staff") return false;
    if (skip.has(i.id)) return false;
    const k = moduleOf(i);
    return k === null || kept.has(k);
  });
  return {
    items,
    modulesToEnable: full.modulesToEnable.filter((k) => kept.has(k)),
  };
}

/** Counts for `POST /onboarding/complete` from the results of the executor. */
export function countsOf(
  plan: SetupPlan,
  results: { id: string; status: "ok" | "skipped" | "failed" }[],
): { items_ok: number; items_failed: number; modules_enabled: number; items_total: number } {
  const byId = new Map(results.map((r) => [r.id, r.status]));
  let ok = 0;
  let failed = 0;
  let modules = 0;
  for (const item of plan.items) {
    const status = byId.get(item.id);
    if (status === "failed") failed += 1;
    else if (status === "ok" || status === "skipped") {
      ok += 1;
      if (status === "ok" && item.kind === "module_enable") modules += 1;
    }
  }
  return { items_ok: ok, items_failed: failed, modules_enabled: modules, items_total: plan.items.length };
}
