// Pure rules of the Pesanan online page (docs/specs/modules/sales-online-orders.md): commission as typed, prices as
// typed, which prices changed. No screen, no network. Money is whole rupiah.

export const MAX_NAME = 40;
export const MAX_COMMISSION_BP = 10_000;
export const MAX_PRICE = 2_000_000_000;
export const MAX_PRICE_BATCH = 500;

/** A channel name is valid when it is 1 to 40 characters after trimming. */
export function validName(raw: string): boolean {
  const n = [...raw.trim()].length;
  return n >= 1 && n <= MAX_NAME;
}

/** True when a name is taken by another active channel (the server repeats this; case does not matter). */
export function nameTaken(
  name: string,
  channels: ReadonlyArray<{ id: string; name: string; archived: boolean }>,
  exceptId = "",
): boolean {
  const n = name.trim().toLowerCase();
  return channels.some((c) => !c.archived && c.id !== exceptId && c.name.trim().toLowerCase() === n);
}

/**
 * Commission as the owner types it, a percent with up to two decimals ("20", "17,5", "17.25"), to basis points.
 * Empty is 0. Null when it is not a number from 0 to 100. Integer maths only: no floats near money.
 */
export function parsePercent(raw: string): number | null {
  const t = raw.trim().replace(",", ".");
  if (t === "") return 0;
  const m = /^(\d{1,3})(?:\.(\d{1,2}))?$/.exec(t);
  if (!m) return null;
  const bp = Number(m[1]) * 100 + Number((m[2] ?? "").padEnd(2, "0"));
  return bp <= MAX_COMMISSION_BP ? bp : null;
}

/** Basis points as the percent text typed back: 1750 gives "17,5", 2000 gives "20", 0 gives "". */
export function percentText(bp: number): string {
  if (bp <= 0) return "";
  const whole = Math.trunc(bp / 100);
  const frac = String(bp % 100)
    .padStart(2, "0")
    .replace(/0+$/, "");
  return frac === "" ? String(whole) : `${whole},${frac}`;
}

/** A price as typed ("Rp 25.000", "25000"): whole rupiah. Empty is "no channel price" (null); undefined when invalid. */
export function parsePrice(raw: string): number | null | undefined {
  const t = raw.replace(/[Rp\s.]/g, "");
  if (t === "") return null;
  if (!/^\d{1,10}$/.test(t)) return undefined;
  const n = Number(t);
  return n <= MAX_PRICE ? n : undefined;
}

export interface PriceChange {
  variant_id: string;
  price: number | null;
}

/**
 * What to send: the variants whose typed price differs from the saved one. `typed` has the text per variant (a missing
 * key means untouched); `saved` is the channel's current price per variant. Null when any typed price is invalid.
 */
export function priceChanges(
  typed: Readonly<Record<string, string>>,
  saved: Readonly<Record<string, number>>,
): PriceChange[] | null {
  const out: PriceChange[] = [];
  for (const [variant, text] of Object.entries(typed)) {
    const price = parsePrice(text);
    if (price === undefined) return null;
    const before = saved[variant] ?? null;
    if (price !== before) out.push({ variant_id: variant, price });
  }
  return out.length > MAX_PRICE_BATCH ? null : out;
}
