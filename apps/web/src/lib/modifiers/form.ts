// Option groups (CORE-09): the form of one group with its options, its checks (the server's bounds), and the
// calls that turn an edit into requests. Prices are typed rupiah, parsed on the text (no floats).
import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { parseRupiah } from "../catalog/price.js";
import { fill } from "../catalog/text.js";

export type ModifierGroup = Schemas["ModifierGroup"];
export type ModifierOption = Schemas["ModifierOption"];
export type CreateGroup = Schemas["CreateModifierGroupRequest"];
export type UpdateGroup = Schemas["UpdateModifierGroupRequest"];
export type CreateOption = Schemas["CreateModifierOptionRequest"];
export type UpdateOption = Schemas["UpdateModifierOptionRequest"];

export const MAX_NAME = 80;
export const MAX_SELECT = 50;
export const MAX_OPTIONS = 50;
export const MAX_GROUPS_PER_PRODUCT = 20;

const v = messages.modifiers.validation;
const r = messages.modifiers.rule;

/** "Wajib pilih 1", "Opsional, maks. 3", ... for a group's bounds. */
export function ruleLabel(min: number, max: number): string {
  if (min === 0) return max === 1 ? r.optionalOne : fill(r.optional, { max });
  return min === max ? fill(r.required, { min }) : fill(r.requiredRange, { min, max });
}

export interface OptionRow {
  /** Stable key for the list; the option id once saved. */
  key: string;
  /** null until the server has it. */
  id: string | null;
  name: string;
  price: string;
  archived: boolean;
}

export interface GroupDraft {
  name: string;
  min: string;
  max: string;
  options: OptionRow[];
}

export function emptyDraft(newKey: () => string): GroupDraft {
  return { name: "", min: "0", max: "1", options: [newOptionRow(newKey())] };
}

export function newOptionRow(key: string): OptionRow {
  return { key, id: null, name: "", price: "0", archived: false };
}

export function draftOf(group: ModifierGroup): GroupDraft {
  return {
    name: group.name,
    min: String(group.min_select),
    max: String(group.max_select),
    options: [...group.options]
      .sort((a, b) => a.sort - b.sort)
      .map((o) => ({
        key: o.id,
        id: o.id,
        name: o.name,
        price: String(o.price_delta),
        archived: o.archived,
      })),
  };
}

export interface DraftErrors {
  name?: string;
  min?: string;
  max?: string;
  options?: string;
  /** Per option row key. */
  rows: Record<string, { name?: string; price?: string }>;
}

function whole(text: string, low: number, high: number): number | null {
  const t = text.trim();
  if (!/^\d{1,2}$/.test(t)) return null;
  const n = Number(t);
  return n >= low && n <= high ? n : null;
}

/** Rows a cashier would see: saved or new, not archived, with something typed. */
function liveRows(draft: GroupDraft): OptionRow[] {
  return draft.options.filter((o) => !o.archived && !(o.id === null && o.name.trim() === ""));
}

export function validate(draft: GroupDraft): DraftErrors {
  const errors: DraftErrors = { rows: {} };
  const name = draft.name.trim();
  if (name === "") errors.name = v.nameRequired;
  else if ([...name].length > MAX_NAME) errors.name = fill(v.nameTooLong, { max: MAX_NAME });
  const min = whole(draft.min, 0, MAX_SELECT);
  const max = whole(draft.max, 1, MAX_SELECT);
  if (min === null) errors.min = v.minNumber;
  if (max === null) errors.max = v.maxNumber;
  const live = liveRows(draft);
  if (min !== null && max !== null && min > max) errors.min = v.minAboveMax;
  else if (min !== null && min > live.length) errors.min = fill(v.minAboveOptions, { n: live.length });
  // A new row left completely empty is ignored; anything typed must be complete.
  for (const row of draft.options) {
    if (row.id === null && row.name.trim() === "" && row.price.trim() === "0") continue;
    const e: { name?: string; price?: string } = {};
    const rowName = row.name.trim();
    if (rowName === "") e.name = v.optionName;
    else if ([...rowName].length > MAX_NAME) e.name = fill(v.nameTooLong, { max: MAX_NAME });
    if (parseRupiah(row.price) === null) e.price = v.optionPrice;
    if (e.name || e.price) errors.rows[row.key] = e;
  }
  if (draft.options.filter((o) => o.id !== null || o.name.trim() !== "").length > MAX_OPTIONS)
    errors.options = fill(v.tooManyOptions, { max: MAX_OPTIONS });
  return errors;
}

export function hasErrors(errors: DraftErrors): boolean {
  return (
    Boolean(errors.name || errors.min || errors.max || errors.options) || Object.keys(errors.rows).length > 0
  );
}

/** Rows that will be sent: saved ones and new ones with a name. */
function keptRows(draft: GroupDraft): OptionRow[] {
  return draft.options.filter((o) => o.id !== null || o.name.trim() !== "");
}

/** The body of `POST /modifier-groups`; options get the ids `optionId` makes (the row key by default). */
export function createBody(
  id: string,
  draft: GroupDraft,
  optionId: (row: OptionRow) => string = (r) => r.key,
  sort = 0,
): CreateGroup {
  return {
    id,
    name: draft.name.trim(),
    min_select: Number(draft.min),
    max_select: Number(draft.max),
    sort,
    options: keptRows(draft)
      .filter((o) => !o.archived)
      .map((o) => ({ id: optionId(o), name: o.name.trim(), price_delta: parseRupiah(o.price) ?? 0 })),
  };
}

export interface EditPlan {
  /** New options, added first so a higher minimum has enough options. */
  add: CreateOption[];
  /** Group fields that changed; sent after the new options. */
  group: UpdateGroup;
  /** Changed saved options (name, price, place, archive), sent last so a lower minimum lets an archive through. */
  options: { id: string; patch: UpdateOption }[];
}

/** What to send to turn `before` into `draft`. Each new option's `sort` is its place in the list. */
export function editPlan(
  before: ModifierGroup,
  draft: GroupDraft,
  optionId: (row: OptionRow) => string = (r) => r.key,
): EditPlan {
  const plan: EditPlan = { add: [], group: {}, options: [] };
  const name = draft.name.trim();
  if (name !== before.name) plan.group.name = name;
  const min = Number(draft.min);
  const max = Number(draft.max);
  if (min !== before.min_select) plan.group.min_select = min;
  if (max !== before.max_select) plan.group.max_select = max;
  keptRows(draft).forEach((row, sort) => {
    const price = parseRupiah(row.price) ?? 0;
    if (row.id === null) {
      if (!row.archived) plan.add.push({ id: optionId(row), name: row.name.trim(), price_delta: price });
      return;
    }
    const old = before.options.find((o) => o.id === row.id);
    if (!old) return;
    const patch: UpdateOption = {};
    if (row.name.trim() !== old.name) patch.name = row.name.trim();
    if (price !== old.price_delta) patch.price_delta = price;
    if (sort !== old.sort) patch.sort = sort;
    if (row.archived !== old.archived) patch.archived = row.archived;
    if (Object.keys(patch).length > 0) plan.options.push({ id: row.id, patch });
  });
  return plan;
}

export function planIsEmpty(plan: EditPlan): boolean {
  return plan.add.length === 0 && plan.options.length === 0 && Object.keys(plan.group).length === 0;
}

/** Moves the item at `index` by `delta` places (−1 up, +1 down); outside the list nothing changes. */
export function move<T>(list: readonly T[], index: number, delta: number): T[] {
  const to = index + delta;
  if (index < 0 || index >= list.length || to < 0 || to >= list.length) return [...list];
  const next = [...list];
  const [item] = next.splice(index, 1);
  next.splice(to, 0, item as T);
  return next;
}

/** Groups that can still be attached to a product: not archived and not attached yet. */
export function attachable(groups: readonly ModifierGroup[], attached: readonly string[]): ModifierGroup[] {
  return groups.filter((g) => !g.archived && !attached.includes(g.id));
}

/** The attached ids that still name a group we know and that is not archived, in their order. */
export function attachedGroups(groups: readonly ModifierGroup[], ids: readonly string[]): ModifierGroup[] {
  return ids.flatMap((id) => groups.find((g) => g.id === id && !g.archived) ?? []);
}

export function sameOrder(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((id, i) => id === b[i]);
}
