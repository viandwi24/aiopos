// Pure helpers of the Satuan screen: quantities are thousandths on the wire ("12" is 12000), rupiah whole.

/** "12" or "0,5" or "0.5" to thousandths; null when it is not a number with at most 3 decimals in 0.001..100000. */
export function parseQty(text: string): number | null {
  const t = text.trim().replace(",", ".");
  if (!/^\d+(\.\d{1,3})?$/.test(t)) return null;
  const [whole, frac = ""] = t.split(".");
  const milli = Number(whole) * 1000 + Number(frac.padEnd(3, "0"));
  return Number.isSafeInteger(milli) && milli >= 1 && milli <= 100_000_000 ? milli : null;
}

/** Thousandths to text: 12000 is "12", 500 is "0,5". */
export function qtyText(milli: number): string {
  const whole = Math.floor(milli / 1000);
  const frac = String(milli % 1000)
    .padStart(3, "0")
    .replace(/0+$/, "");
  return frac === "" ? String(whole) : `${whole},${frac}`;
}

/** Whole rupiah typed by a person ("12.500" or "12500"); null otherwise. */
export function parseRp(text: string): number | null {
  const t = text.trim().replace(/^rp\.?\s*/i, "");
  if (!/^\d{1,3}(\.\d{3})+$|^\d+$/.test(t)) return null;
  const n = Number(t.replace(/\./g, ""));
  return Number.isSafeInteger(n) && n <= 2_000_000_000 ? n : null;
}
