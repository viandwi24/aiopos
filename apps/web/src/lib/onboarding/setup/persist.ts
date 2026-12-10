// Answers of the wizard <-> the JSON the server stores (`PUT /v1/onboarding`). Pure, no network.
// The server accepts only known top-level keys, nesting up to four levels and short strings, and refuses any key
// that names a PIN or a password. A PIN never reaches this file: staff are created at once (step 5) and only
// `{id, name}` is kept. Payment codes are stored as values, not as keys, because a custom method named like
// "voucher token" would make a refused key.

import { emptyAnswers } from "./plan.js";
import { SUBTYPES } from "./subtypes.js";
import type { BusinessSubtype, SellingWay, TeamSize } from "./types.js";
import type {
  CurrentState,
  InlineValue,
  ModuleAnswer,
  SetupAnswers,
  StepKey,
  TaxAnswer,
} from "./types-plan.js";

export const STEP_ORDER: readonly StepKey[] = [
  "type",
  "scale",
  "selling",
  "payments",
  "staff",
  "modules",
  "summary",
];

const SELLING: readonly SellingWay[] = [
  "dine_in",
  "takeaway",
  "delivery_own",
  "delivery_apps",
  "online_store",
  "marketplace",
  "wholesale",
];
const TEAMS: readonly TeamSize[] = ["solo", "small", "large"];

/** What the wizard keeps besides `SetupAnswers`. */
export interface Extras {
  /** Item ids the owner unticked in the summary. */
  excluded: string[];
  /** True once the owner answered the "change the starting look of the cashier" question. */
  presetDecided: boolean;
}

export const EMPTY_EXTRAS: Extras = { excluded: [], presetDecided: false };

const MAX_TEXT = 80;
const clip = (s: string) => [...s].slice(0, MAX_TEXT).join("");

export function toServerAnswers(a: SetupAnswers, extras: Extras): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  if (a.subtype) out.subtype = a.subtype;
  if (extras.presetDecided) out.preset_confirmed = a.confirmPresetChange;
  if (a.team) out.team = a.team;
  out.multi_outlet = a.multiOutlet;
  if (a.selling) out.selling = [...a.selling];
  if (a.payments) {
    const on: string[] = [];
    const off: string[] = [];
    for (const [code, active] of Object.entries(a.payments)) (active ? on : off).push(code);
    out.payments = { on, off };
  }
  out.tax = {
    mode: a.tax.mode,
    name: clip(a.tax.name),
    tax_percent: clip(a.tax.taxPercent),
    service_percent: clip(a.tax.servicePercent),
    inclusive: a.tax.inclusive === null ? "keep" : a.tax.inclusive ? "yes" : "no",
  };
  out.staff = { mode: a.staff.mode, created: a.staff.created.map((s) => ({ id: s.id, name: clip(s.name) })) };
  const modules: Record<string, string> = {};
  const inline: Record<string, Record<string, InlineValue>> = {};
  for (const [key, m] of Object.entries(a.modules)) {
    modules[key] = m.answer;
    if (Object.keys(m.inputs).length > 0) inline[key] = m.inputs;
  }
  out.modules = modules;
  out.inline = inline;
  if (a.categories) out.categories = a.categories.map((c) => ({ name: clip(c.name), enabled: c.enabled }));
  out.excluded = extras.excluded.slice(0, 64);
  out.skipped = [...a.skipped];
  return out;
}

const isRecord = (v: unknown): v is Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v);
const strings = (v: unknown): string[] =>
  Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];

function inlineValue(v: unknown): InlineValue | null {
  if (typeof v === "number" && Number.isFinite(v)) return v;
  if (typeof v === "string" || typeof v === "boolean") return v;
  if (Array.isArray(v) && v.every((x) => typeof x === "string")) return v as string[];
  return null;
}

/** Reads what the server returned; anything unexpected falls back to the starting answers (never a crash). */
export function fromServerAnswers(
  raw: unknown,
  current: CurrentState,
  subtypeField?: string | null,
): { answers: SetupAnswers; extras: Extras } {
  const r = isRecord(raw) ? raw : {};
  const known = new Set<string>(SUBTYPES.map((s) => s.key));
  const rawSubtype = typeof r.subtype === "string" ? r.subtype : subtypeField;
  const subtype = rawSubtype && known.has(rawSubtype) ? (rawSubtype as BusinessSubtype) : null;
  const base = emptyAnswers(current, subtype);

  const selling = Array.isArray(r.selling)
    ? strings(r.selling).filter((s): s is SellingWay => (SELLING as readonly string[]).includes(s))
    : null;
  const team =
    typeof r.team === "string" && (TEAMS as readonly string[]).includes(r.team) ? (r.team as TeamSize) : null;

  let payments = base.payments;
  if (isRecord(r.payments)) {
    const merged: Record<string, boolean> = { ...(base.payments ?? {}) };
    const codes = new Set(Object.keys(merged));
    for (const c of strings(r.payments.on)) if (codes.has(c)) merged[c] = true;
    for (const c of strings(r.payments.off)) if (codes.has(c)) merged[c] = false;
    payments = merged;
  }

  const t = isRecord(r.tax) ? r.tax : {};
  const tax: TaxAnswer = {
    ...base.tax,
    mode: t.mode === "yes" || t.mode === "later" || t.mode === "no" ? t.mode : "no",
    name: typeof t.name === "string" ? t.name : base.tax.name,
    taxPercent: typeof t.tax_percent === "string" ? t.tax_percent : base.tax.taxPercent,
    servicePercent: typeof t.service_percent === "string" ? t.service_percent : base.tax.servicePercent,
    inclusive: t.inclusive === "yes" ? true : t.inclusive === "no" ? false : null,
  };

  const s = isRecord(r.staff) ? r.staff : {};
  const created = Array.isArray(s.created)
    ? s.created.flatMap((c) =>
        isRecord(c) && typeof c.id === "string" && typeof c.name === "string"
          ? [{ id: c.id, name: c.name }]
          : [],
      )
    : [];
  const staffMode: "solo" | "team" | null =
    s.mode === "solo" || s.mode === "team" ? s.mode : created.length > 0 ? "team" : null;
  const staff = { mode: staffMode, created };

  const modules: Record<string, ModuleAnswer> = {};
  const inline = isRecord(r.inline) ? r.inline : {};
  if (isRecord(r.modules)) {
    for (const [key, ans] of Object.entries(r.modules)) {
      if (ans !== "yes" && ans !== "later") continue;
      const inputs: Record<string, InlineValue> = {};
      const stored = inline[key];
      if (isRecord(stored)) {
        for (const [id, v] of Object.entries(stored)) {
          const value = inlineValue(v);
          if (value !== null) inputs[id] = value;
        }
      }
      modules[key] = { answer: ans, inputs };
    }
  }

  const categories = Array.isArray(r.categories)
    ? r.categories.flatMap((c) =>
        isRecord(c) && typeof c.name === "string" ? [{ name: c.name, enabled: c.enabled !== false }] : [],
      )
    : null;

  const skipped = strings(r.skipped).filter((x): x is StepKey =>
    (STEP_ORDER as readonly string[]).includes(x),
  );

  const presetDecided = typeof r.preset_confirmed === "boolean";
  return {
    answers: {
      ...base,
      confirmPresetChange: r.preset_confirmed === true,
      team,
      multiOutlet: r.multi_outlet === true,
      selling,
      payments,
      tax,
      staff,
      modules,
      categories,
      skipped,
    },
    extras: { excluded: strings(r.excluded), presetDecided },
  };
}

/** The step a saved key means, or the first step for a key this version does not know. */
export function stepIndexOf(step: string | null | undefined): number {
  const at = STEP_ORDER.indexOf((step ?? "") as StepKey);
  return at < 0 ? 0 : at;
}
