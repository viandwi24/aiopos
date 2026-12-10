// What the cashier knows synchronously about serialized goods, in memory (offline, no fetch): which variants are
// serialized, which numbers this outlet can still sell, and the numbers picked per cart line. The slot component
// fills the first two from the local store whenever a sync run ends and empties them when the module goes off. Pure
// apart from the module-level maps.

import type { ImeiKind, ImeiUnitRow, ImeiVariantRow } from "./rows";

let kinds = new Map<string, ImeiKind>();
let byVariant = new Map<string, Set<string>>();
const picks = new Map<string, string[]>();
/**
 * Numbers this tablet put on a sale: hidden from the pick list for a while, until the server's pull drops them (it
 * sold them) or the mark expires (a refund can make the same unit sellable again).
 */
const sold = new Map<string, number>();
const SOLD_MARK_MS = 10 * 60 * 1000;

export function setImei(
  variants: ReadonlyArray<ImeiVariantRow>,
  units: ReadonlyArray<ImeiUnitRow>,
  now: number = Date.now(),
): void {
  for (const [serial, at] of sold) if (now - at > SOLD_MARK_MS) sold.delete(serial);
  const k = new Map<string, ImeiKind>();
  for (const v of variants) if (!v.archived_at) k.set(v.id, v.kind);
  const u = new Map<string, Set<string>>();
  for (const x of units) {
    if (x.archived_at || !k.has(x.variant_id) || sold.has(x.serial)) continue;
    const set = u.get(x.variant_id) ?? new Set<string>();
    set.add(x.serial);
    u.set(x.variant_id, set);
  }
  kinds = k;
  byVariant = u;
}

export function clearImei(): void {
  setImei([], []);
  picks.clear();
  sold.clear();
}

export function kindOf(variantId: string): ImeiKind | undefined {
  return kinds.get(variantId);
}

export function serializedVariants(): ReadonlySet<string> {
  return new Set(kinds.keys());
}

export function availableOf(variantId: string): ReadonlySet<string> {
  return byVariant.get(variantId) ?? new Set<string>();
}

export function picksOf(lineId: string): readonly string[] {
  return picks.get(lineId) ?? [];
}

export function setPicks(lineId: string, serials: readonly string[]): void {
  if (serials.length === 0) picks.delete(lineId);
  else picks.set(lineId, [...serials]);
}

export function allPicks(): ReadonlyMap<string, readonly string[]> {
  return picks;
}

/** Numbers picked on lines other than `lineId`. */
export function takenElsewhere(lineId: string): ReadonlySet<string> {
  const out = new Set<string>();
  for (const [id, list] of picks) if (id !== lineId) for (const s of list) out.add(s);
  return out;
}

/** Called by the sale hook: these numbers leave the pick list until the server's answer arrives. */
export function markSold(serials: Iterable<string>, now: number = Date.now()): void {
  const list = [...serials];
  for (const s of list) sold.set(s, now);
  for (const set of byVariant.values()) for (const s of list) set.delete(s);
}

// Lines the pay guard stopped ("Bayar" without numbers): the pick button of such a line is outlined until it is complete.
const flagged = new Set<string>();
const listeners = new Set<() => void>();

/** Marks cart lines whose numbers are missing; the slot components outline them. */
export function flagLines(lineIds: Iterable<string>): void {
  flagged.clear();
  for (const id of lineIds) flagged.add(id);
  for (const l of listeners) l();
}

export function isFlagged(lineId: string): boolean {
  return flagged.has(lineId);
}

/** Calls `fn` whenever the flagged lines change. Returns the way to stop. */
export function onFlagChange(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}
