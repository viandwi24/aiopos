// Option groups on a cart line (CORE-09): which groups a product asks, whether a choice meets each group's
// min/max, and the options copied onto the line (name and price at the moment of choosing, rule 4). Pure.
// The line total is still computed only by `computeOrder` (it takes `modifiers_total` as an input).

import type { Catalog, CatalogProduct, LineModifier, ModifierGroup } from "./types";

/** Chosen option ids per group id. */
export type Selection = Readonly<Record<string, ReadonlyArray<string>>>;

export type GroupProblem = "below_min" | "above_max" | "unknown_option";

/** The groups of a product in the order the owner set, only those this device has. */
export function productGroups(product: CatalogProduct, catalog: Catalog): ModifierGroup[] {
  const groups = catalog.modifierGroups ?? {};
  return (product.modifier_group_ids ?? []).flatMap((id) => (groups[id] ? [groups[id]] : []));
}

export function hasOptions(product: CatalogProduct, catalog: Catalog): boolean {
  return productGroups(product, catalog).length > 0;
}

/** A choice nobody has touched yet: nothing chosen. Required groups stay unmet until the cashier picks. */
export function emptySelection(groups: ReadonlyArray<ModifierGroup>): Record<string, string[]> {
  return Object.fromEntries(groups.map((g) => [g.id, []]));
}

/** What is wrong with each group, by group id. Empty when the line may go into the cart. */
export function checkSelection(
  groups: ReadonlyArray<ModifierGroup>,
  selection: Selection,
): Record<string, GroupProblem> {
  const problems: Record<string, GroupProblem> = {};
  for (const g of groups) {
    const picked = selection[g.id] ?? [];
    const known = new Set(g.options.map((o) => o.id));
    if (picked.some((id) => !known.has(id)) || new Set(picked).size !== picked.length)
      problems[g.id] = "unknown_option";
    else if (picked.length < g.min_select) problems[g.id] = "below_min";
    else if (picked.length > g.max_select) problems[g.id] = "above_max";
  }
  return problems;
}

/**
 * One tap on an option. A group of at most one behaves like a radio (the tap replaces the choice; a second tap
 * on a group that is not required clears it); a group of more toggles, and refuses a choice past its maximum.
 */
export function toggleOption(
  group: ModifierGroup,
  picked: ReadonlyArray<string>,
  optionId: string,
): string[] {
  const on = picked.includes(optionId);
  if (group.max_select === 1) {
    if (on) return group.min_select >= 1 ? [...picked] : [];
    return [optionId];
  }
  if (on) return picked.filter((id) => id !== optionId);
  if (picked.length >= group.max_select) return [...picked];
  return [...picked, optionId];
}

/** The options as copied onto the line, in group order then option order. Null when the choice is not valid. */
export function toLineModifiers(
  groups: ReadonlyArray<ModifierGroup>,
  selection: Selection,
): LineModifier[] | null {
  if (Object.keys(checkSelection(groups, selection)).length > 0) return null;
  const out: LineModifier[] = [];
  for (const g of groups) {
    const picked = new Set(selection[g.id] ?? []);
    for (const o of g.options) {
      if (!picked.has(o.id)) continue;
      out.push({
        group_id: g.id,
        group_name: g.name,
        modifier_id: o.id,
        name: o.name,
        price_delta: o.price_delta,
      });
    }
  }
  return out;
}

/** The `modifiers_total` input of `computeOrder`: what the chosen options add to one unit. */
export function modifiersTotal(mods: ReadonlyArray<LineModifier> | undefined): number {
  return (mods ?? []).reduce((sum, m) => sum + m.price_delta, 0);
}

/** Same options in the same order: a second tap with the same choice adds to that line instead of a new one. */
export function sameModifiers(
  a: ReadonlyArray<LineModifier> | undefined,
  b: ReadonlyArray<LineModifier> | undefined,
): boolean {
  const x = a ?? [];
  const y = b ?? [];
  return x.length === y.length && x.every((m, i) => m.modifier_id === y[i].modifier_id);
}

/** "Less sugar, Extra shot" for the cart line and the receipt. */
export function modifierText(mods: ReadonlyArray<LineModifier> | undefined): string {
  return (mods ?? []).map((m) => m.name).join(", ");
}
