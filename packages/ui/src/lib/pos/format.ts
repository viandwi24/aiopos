// The only maker of rupiah text (docs/engineering/coding-standards.md rule 9, DESIGN.md section 4).
// Integer rupiah in, text out. Full: `Rp12.500`. Compact: `Rp1,2 jt`, `Rp800rb`.
// A negative amount uses the real minus sign (U+2212), not a hyphen: `−Rp12.500`.

const MINUS = "−";

export interface FormatIDROptions {
  /** Short form for charts and small cards: `Rp1,2 jt`. */
  compact?: boolean;
  /** Leave out the `Rp` prefix (chart axes: `800rb`). Default true. */
  symbol?: boolean;
}

const UNITS: ReadonlyArray<{ size: number; suffix: string }> = [
  { size: 1_000, suffix: "rb" },
  { size: 1_000_000, suffix: " jt" },
  { size: 1_000_000_000, suffix: " M" },
  { size: 1_000_000_000_000, suffix: " T" },
];

function group(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ".");
}

/** One decimal, comma as separator, no trailing `,0`. Half up, integer maths only. */
function oneDecimal(tenths: number): string {
  const whole = Math.floor(tenths / 10);
  const frac = tenths % 10;
  return frac === 0 ? `${whole}` : `${whole},${frac}`;
}

function compactNumber(abs: number): string {
  if (abs < 1_000) return `${abs}`;
  let i = 0;
  while (i < UNITS.length - 1 && abs >= (UNITS[i + 1]?.size ?? Number.POSITIVE_INFINITY)) i++;
  let unit = UNITS[i];
  let tenths = Math.floor((abs * 10 + (unit?.size ?? 1) / 2) / (unit?.size ?? 1));
  // 999.950 rounds to "1000rb"; show "1 jt" instead.
  const next = UNITS[i + 1];
  if (tenths >= 10_000 && next) {
    unit = next;
    tenths = Math.floor((abs * 10 + next.size / 2) / next.size);
  }
  return `${oneDecimal(tenths)}${unit?.suffix ?? ""}`;
}

/** Throws RangeError for a value that is not a safe integer: money is never fractional (ADR-0006). */
export function formatIDR(amount: number, options: FormatIDROptions = {}): string {
  if (!Number.isSafeInteger(amount)) {
    throw new RangeError(`formatIDR needs a whole number of rupiah, got ${amount}`);
  }
  const { compact = false, symbol = true } = options;
  const abs = Math.abs(amount);
  const body = compact ? compactNumber(abs) : group(`${abs}`);
  const text = `${symbol ? "Rp" : ""}${body}`;
  return amount < 0 ? `${MINUS}${text}` : text;
}
