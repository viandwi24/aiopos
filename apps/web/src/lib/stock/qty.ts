// Stock quantities (CORE-28): the API sends and takes decimal text with at most three decimals ("12.5", "-2").
// Here they are whole thousandths in a safe-integer number, the same rule as the server's `qty.go`, so no binary
// fraction ever touches a quantity. People type them the Indonesian way ("12,5"); a dot is read as the decimal
// mark too, since that is what the API itself writes. Thousand separators are not accepted in input.

/** The largest quantity (in units) one movement or count may carry, as on the server. */
const MAX_UNITS = 1_000_000_000;

/** Thousandths from the API's decimal text, or null for text the server would never send. */
export function fromApi(text: string | null | undefined): number | null {
  if (text === null || text === undefined) return null;
  const match = /^([+-]?)(\d{1,10})(?:\.(\d{1,3}))?$/.exec(text.trim());
  if (!match) return null;
  const whole = Number(match[2]);
  if (whole > MAX_UNITS) return null;
  const frac = Number((match[3] ?? "").padEnd(3, "0"));
  const value = whole * 1000 + frac;
  return match[1] === "-" ? -value : value;
}

/** The API's decimal text: 12500 -> "12.5", -2000 -> "-2". */
export function toApi(milli: number): string {
  const sign = milli < 0 ? "-" : "";
  const abs = Math.abs(milli);
  const whole = Math.trunc(abs / 1000);
  const frac = abs % 1000;
  const tail = frac === 0 ? "" : `.${String(frac).padStart(3, "0").replace(/0+$/, "")}`;
  return `${sign}${whole}${tail}`;
}

export type ParsedQty =
  | { ok: true; milli: number }
  | { ok: false; reason: "empty" | "invalid" | "too_large" };

/**
 * What a person typed: an optional sign, digits, and up to three decimals after a comma or a dot.
 * `signed` lets a leading minus through (adjustments); counts and minimums are never negative.
 */
export function parseQty(input: string, { signed = false }: { signed?: boolean } = {}): ParsedQty {
  const text = input.trim().replace(/\s+/g, "");
  if (text === "") return { ok: false, reason: "empty" };
  const match = /^([+-]?)(\d+)(?:[.,](\d{1,3}))?$/.exec(text);
  if (!match) return { ok: false, reason: "invalid" };
  if (match[1] === "-" && !signed) return { ok: false, reason: "invalid" };
  const digits = (match[2] ?? "").replace(/^0+(?=\d)/, "");
  if (digits.length > 10 || Number(digits) > MAX_UNITS) return { ok: false, reason: "too_large" };
  const value = Number(digits) * 1000 + Number((match[3] ?? "").padEnd(3, "0"));
  return { ok: true, milli: match[1] === "-" ? -value : value };
}

/**
 * Indonesian display: dots group thousands, a comma marks decimals ("1.250,5"). `sign` adds "+" to
 * positive numbers (movements, differences). Text that is not a quantity is shown as it came.
 */
export function formatQty(value: string | number | null | undefined, { sign = false } = {}): string {
  const milli = typeof value === "number" ? value : fromApi(value);
  if (milli === null) return typeof value === "string" ? value : "–";
  const abs = Math.abs(milli);
  const whole = Math.trunc(abs / 1000)
    .toString()
    .replace(/\B(?=(\d{3})+(?!\d))/g, ".");
  const frac = abs % 1000;
  const tail = frac === 0 ? "" : `,${String(frac).padStart(3, "0").replace(/0+$/, "")}`;
  const lead = milli < 0 ? "−" : sign && milli > 0 ? "+" : "";
  return `${lead}${whole}${tail}`;
}

/** The text to put back in an input: no grouping, comma decimals ("12,5"). Empty for null. */
export function inputText(value: string | null | undefined): string {
  const milli = fromApi(value);
  return milli === null ? "" : toApi(milli).replace(".", ",");
}
