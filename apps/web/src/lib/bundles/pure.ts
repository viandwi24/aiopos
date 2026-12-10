// Pure helpers of the Paket screen: whole numbers only.

/** A whole count from 1 to 1000 typed by a person; null otherwise. */
export function parseCount(text: string): number | null {
  const t = text.trim();
  if (!/^\d{1,4}$/.test(t)) return null;
  const n = Number(t);
  return n >= 1 && n <= 1000 ? n : null;
}

export interface CostLine {
  qty: number;
  cost: number | null;
}

/** The cost of a bundle from its components now; `complete` is false when one has no cost (it is left out). */
export function costPreview(lines: readonly CostLine[]): { total: number; complete: boolean } {
  let total = 0;
  let complete = true;
  for (const l of lines) {
    if (l.cost === null) complete = false;
    else total += l.qty * l.cost;
  }
  return { total, complete };
}
