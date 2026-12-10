// Pure rules of the Meja page (docs/specs/modules/fnb-tables.md): names for tables added in a batch, checks the
// server repeats. No screen, no network.

export const MAX_NAME = 40;
export const MAX_BATCH = 50;

/** A table or area name is valid when it is 1 to 40 characters after trimming. */
export function validName(raw: string): boolean {
  const n = [...raw.trim()].length;
  return n >= 1 && n <= MAX_NAME;
}

/** The next number after the highest "<prefix> <n>" among the names; 1 when none. "Meja 9", "Meja 10" gives 11. */
export function nextNumber(prefix: string, names: ReadonlyArray<string>): number {
  const head = `${prefix.trim().toLowerCase()} `;
  let top = 0;
  for (const raw of names) {
    const n = raw.trim().toLowerCase();
    if (!n.startsWith(head)) continue;
    const tail = n.slice(head.length);
    if (/^\d{1,6}$/.test(tail)) top = Math.max(top, Number(tail));
  }
  return top + 1;
}

/** Names for a batch: ("Meja", 5, 3) gives "Meja 5", "Meja 6", "Meja 7". Null when the count is not 1 to 50. */
export function batchNames(prefix: string, start: number, count: number): string[] | null {
  const p = prefix.trim();
  if (!Number.isInteger(count) || count < 1 || count > MAX_BATCH) return null;
  if (!Number.isInteger(start) || start < 0) return null;
  const names = Array.from({ length: count }, (_, i) => `${p} ${start + i}`);
  return names.every(validName) ? names : null;
}

/** Seats as typed: empty is "not set" (null), otherwise 1 to 99; undefined when it is not a number in range. */
export function parseSeats(raw: string): number | null | undefined {
  const t = raw.trim();
  if (t === "") return null;
  if (!/^\d{1,2}$/.test(t)) return undefined;
  const n = Number(t);
  return n >= 1 && n <= 99 ? n : undefined;
}

/** A name already used by a live table or area at the outlet, ignoring case (the server refuses it too). */
export function nameTaken(name: string, others: ReadonlyArray<string>): boolean {
  const n = name.trim().toLowerCase();
  return others.some((o) => o.trim().toLowerCase() === n);
}
