// Ready-made discounts (PAR-02): order, form checks, display text and the sentence for each refusal. A preset is
// a plain discount (kind and value as the cashier types them); no amount of money is computed here.
import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";
import { bpToPercent, percentToBp, rupiahInput } from "../settings/form.js";

export type DiscountPreset = Schemas["DiscountPreset"];
export type DiscountKind = DiscountPreset["kind"];
export type DiscountScope = DiscountPreset["scope"];

export const MAX_PRESETS = 50;
export const MAX_NAME = 60;
export const KINDS: readonly DiscountKind[] = ["percent", "amount"];
export const SCOPES: readonly DiscountScope[] = ["both", "order", "line"];

const m = messages.discountPresets;

/** Presets in display order (`sort`, then name). */
export function ordered(list: readonly DiscountPreset[]): DiscountPreset[] {
  return [...list].sort((a, b) => a.sort - b.sort || a.name.localeCompare(b.name, "id"));
}

/** The ids after moving `id` by `delta`; the same order when it cannot move. */
export function moveId(list: readonly DiscountPreset[], id: string, delta: -1 | 1): string[] {
  const ids = ordered(list).map((x) => x.id);
  const at = ids.indexOf(id);
  const to = at + delta;
  if (at === -1 || to < 0 || to >= ids.length) return ids;
  [ids[at], ids[to]] = [ids[to] as string, ids[at] as string];
  return ids;
}

/** Presets put in the order of `ids` (sort rewritten), to show a move before the server answers. */
export function applyOrder(list: readonly DiscountPreset[], ids: readonly string[]): DiscountPreset[] {
  return ids.flatMap((id, sort) => {
    const found = list.find((x) => x.id === id);
    return found ? [{ ...found, sort }] : [];
  });
}

/** "10%" or "Rp5.000" for the list. `formatMoney` is the admin's rupiah formatter. */
export function valueText(
  p: Pick<DiscountPreset, "kind" | "value">,
  formatMoney: (n: number) => string,
): string {
  return p.kind === "percent"
    ? fill(m.valueOf.percent, { value: bpToPercent(p.value) })
    : formatMoney(p.value);
}

/** The text a form field starts with for a stored value. */
export function valueInput(kind: DiscountKind, value: number): string {
  return kind === "percent" ? bpToPercent(value) : String(value);
}

/** The stored value for what was typed (basis points for percent, rupiah for amount), or null when invalid. */
export function parseValue(kind: DiscountKind, text: string): number | null {
  if (kind === "percent") {
    const bp = percentToBp(text);
    return bp !== null && bp >= 1 ? bp : null;
  }
  const n = rupiahInput(text);
  return n !== null && n >= 1 ? n : null;
}

/** Why a name cannot be sent, or null. A name in another case counts as taken; `selfId` is the preset being edited. */
export function nameProblem(name: string, list: readonly DiscountPreset[], selfId?: string): string | null {
  const n = name.trim();
  if (n === "") return m.form.nameRequired;
  if ([...n].length > MAX_NAME) return fill(m.form.nameTooLong, { max: MAX_NAME });
  if (
    list.some((x) => x.id !== selfId && x.name.trim().toLocaleLowerCase("id") === n.toLocaleLowerCase("id"))
  )
    return m.form.nameTaken;
  return null;
}

export function presetProblemText(problem: ApiProblem): string {
  return problemSentence(
    problem,
    {
      discount_preset_limit: m.errors.discount_preset_limit,
      discount_preset_name_taken: m.errors.discount_preset_name_taken,
      discount_preset_order_mismatch: m.errors.discount_preset_order_mismatch,
      discount_preset_not_found: m.errors.discount_preset_not_found,
    },
    { forbidden: m.errors.forbidden, notFound: m.errors.discount_preset_not_found },
  );
}
