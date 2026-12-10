// Picks and orders the module cards of step 6 (spec "Kartu modul", "Peta jenis toko ke modul").
// The list comes from the server's modules, so a new module shows up without changing the wizard.
import { type Condition, conditionOf } from "./fit.js";
import { MODULE_SETUPS } from "./modules/index.js";
import type { Fit, InlineInput, ModuleSetup } from "./types.js";
import type { InlineValue, ModuleAnswer, SetupAnswers, SetupModule } from "./types-plan.js";

export const MAX_MAIN_CARDS = 6;

export interface SetupCard {
  key: string;
  setup: ModuleSetup;
  /** True when the module has no entry: name and description come from the server. */
  generic: boolean;
  name: string;
  description?: string;
  /** Effective fit after the answers of steps 2 and 3. */
  fit: Fit;
  /** "Ya" starts checked (still confirmed in the summary). Never true for a module that is already active or a mock. */
  preselected: boolean;
  /** Raised by an answer of step 2 or 3. */
  triggered: boolean;
  /** Already on: "Sudah aktif", no way to switch it off here. */
  active: boolean;
  mock: boolean;
  dependsOn: string[];
  /** "main" = path of the six cards, "more" = "Modul lain yang mungkin berguna". */
  lane: "main" | "more";
}

export function genericSetup(m: SetupModule): ModuleSetup {
  return {
    key: m.key,
    group: "other",
    questionKey: "setup.generic.question",
    descriptionKey: "setup.generic.description",
    illustration: "module-generic",
    weight: 1000,
    fit: {},
    dependsOn: m.depends_on ?? [],
    effects: [{ kind: "enable_module" }],
  };
}

function matches(cond: Condition | undefined, answers: SetupAnswers): boolean {
  if (!cond) return true;
  if (cond.selling && !cond.selling.some((s) => answers.selling?.includes(s))) return false;
  if (cond.team && !(answers.team && cond.team.includes(answers.team))) return false;
  return true;
}

function triggered(setup: ModuleSetup, answers: SetupAnswers): boolean {
  const t = setup.triggers;
  if (!t) return false;
  if (t.selling?.some((s) => answers.selling?.includes(s))) return true;
  if (t.team && answers.team && t.team.includes(answers.team)) return true;
  return false;
}

interface Ranked {
  card: SetupCard;
  rank: number;
  inMain: boolean;
}

/** Cards for the current answers: at most six on the main path, the rest in `more`; every server module appears once. */
export function pickCards(
  answers: SetupAnswers,
  modules: SetupModule[],
): { main: SetupCard[]; more: SetupCard[] } {
  const ranked: Ranked[] = [];
  for (const m of modules) {
    const entry = MODULE_SETUPS[m.key];
    const setup = entry ?? genericSetup(m);
    const generic = !entry;
    const subtype = answers.subtype;
    let fit: Fit = subtype ? (setup.fit[subtype] ?? "hide") : "hide";
    const trig = triggered(setup, answers);
    if (fit === "hide" && trig) fit = "offer";
    // "(jika X)" holds the card back (it stays in "more") until the answer exists.
    const cond = subtype && fit !== "hide" ? (conditionOf(subtype, m.key) ?? setup.onlyIf) : setup.onlyIf;
    const held = fit !== "hide" && !matches(cond, answers) && !trig;
    const mock = setup.honesty === "mock";
    const preselected = fit === "preselect" && !held && !mock && !m.active;
    const rank = fit === "preselect" && !held ? 0 : trig ? 1 : fit === "offer" && !held ? 2 : 3;
    ranked.push({
      card: {
        key: m.key,
        setup,
        generic,
        name: m.name,
        description: m.description,
        fit: fit === "preselect" && mock ? "offer" : fit,
        preselected,
        triggered: trig,
        active: m.active,
        mock,
        dependsOn: [...new Set([...setup.dependsOn, ...(m.depends_on ?? [])])],
        lane: "more",
      },
      rank,
      inMain: rank < 3 && setup.key !== "insights.daily_tally" && !generic,
    });
  }
  const order = (a: Ranked, b: Ranked) =>
    a.rank - b.rank || a.card.setup.weight - b.card.setup.weight || a.card.key.localeCompare(b.card.key);
  const candidates = ranked.filter((r) => r.inMain).sort(order);
  const main = candidates.slice(0, MAX_MAIN_CARDS).map((r) => ({ ...r.card, lane: "main" as const }));
  const mainKeys = new Set(main.map((c) => c.key));
  const more = ranked
    .filter((r) => !mainKeys.has(r.card.key))
    .sort((a, b) => a.card.setup.weight - b.card.setup.weight || a.card.key.localeCompare(b.card.key))
    .map((r) => r.card);
  return { main, more };
}

/** The value a field starts with. */
export function inputDefault(input: InlineInput): InlineValue {
  switch (input.kind) {
    case "count":
    case "checkbox":
      return input.default;
    case "text":
      return "";
    case "multi":
      return [...input.defaults];
  }
}

function defaultInputs(setup: ModuleSetup): Record<string, InlineValue> {
  return Object.fromEntries((setup.inline ?? []).map((i) => [i.id, inputDefault(i)]));
}

/** Starting answers of the cards: preselected ones are "yes", nothing else is ever answered for the owner. */
export function defaultModuleAnswers(cards: SetupCard[]): Record<string, ModuleAnswer> {
  const out: Record<string, ModuleAnswer> = {};
  for (const c of cards) {
    if (c.preselected && !c.active) out[c.key] = { answer: "yes", inputs: defaultInputs(c.setup) };
  }
  return out;
}

/** Sets one card's answer. "later" also lowers every card that depends on it, so QR never waits on a table that stays off. */
export function setModuleAnswer(
  answers: SetupAnswers,
  key: string,
  answer: "yes" | "later",
  modules: SetupModule[],
  inputs?: Record<string, InlineValue>,
): SetupAnswers {
  const cards = [...pickCards(answers, modules).main, ...pickCards(answers, modules).more];
  const byKey = new Map(cards.map((c) => [c.key, c]));
  const next = { ...answers.modules };
  const set = (k: string, a: "yes" | "later", i?: Record<string, InlineValue>) => {
    const card = byKey.get(k);
    const base = next[k]?.inputs ?? (card ? defaultInputs(card.setup) : {});
    next[k] = { answer: a, inputs: i ?? base };
  };
  set(key, answer, inputs);
  if (answer === "later") {
    const lowered = new Set([key]);
    let changed = true;
    while (changed) {
      changed = false;
      for (const c of cards) {
        if (lowered.has(c.key) || c.active) continue;
        if (c.dependsOn.some((d) => lowered.has(d)) && next[c.key]?.answer === "yes") {
          set(c.key, "later");
          lowered.add(c.key);
          changed = true;
        }
      }
    }
  }
  return { ...answers, modules: next };
}
