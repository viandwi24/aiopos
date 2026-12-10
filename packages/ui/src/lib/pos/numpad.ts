// Pure rules of the numpad, kept apart from the component so they test without a DOM.

export type NumpadMode = "amount" | "pin";

export type NumpadKey = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9" | "00" | "back" | "clear";

export interface NumpadRules {
  mode: NumpadMode;
  /** Most digits allowed. Amount: 12 (Rp999.999.999.999 fits the 10^12 order cap). PIN: 6. */
  maxLength: number;
}

export const DEFAULT_MAX: Record<NumpadMode, number> = { amount: 12, pin: 6 };

/** The next value after a key press. Always digits only; the old value is returned when the key is refused. */
export function applyKey(value: string, key: NumpadKey, rules: NumpadRules): string {
  if (key === "clear") return "";
  if (key === "back") return value.slice(0, -1);
  if (key === "00" && rules.mode === "pin") return value;
  let next = value + key;
  if (rules.mode === "amount") {
    // No leading zeros: "0" then "5" is "5"; "0" then "00" stays "0".
    next = next.replace(/^0+(?=\d)/, "");
  }
  return next.length > rules.maxLength ? value : next;
}

/** Digits to whole rupiah. Empty is 0. */
export function digitsToAmount(digits: string): number {
  return digits === "" ? 0 : Number.parseInt(digits, 10);
}

/** Map a physical key to a numpad key, or null when the key is not ours. */
export function keyFromEvent(key: string): NumpadKey | "enter" | null {
  if (/^[0-9]$/.test(key)) return key as NumpadKey;
  if (key === "Backspace") return "back";
  if (key === "Delete" || key === "Escape") return "clear";
  if (key === "Enter") return "enter";
  return null;
}
