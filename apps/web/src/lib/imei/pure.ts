// Pure helpers of the IMEI admin: turning pasted text into numbers, and the Luhn check shown before sending.
// The server checks again (apps/api/internal/modules/imei); this only saves a round trip.

/** Numbers from pasted text: split on new lines, commas, semicolons, tabs and spaces; upper-case; no repeats. */
export function parseSerials(text: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of text.split(/[\s,;]+/)) {
    const s = part.trim().toUpperCase();
    if (s !== "" && !seen.has(s)) {
      seen.add(s);
      out.push(s);
    }
  }
  return out;
}

export function luhnValid(digits: string): boolean {
  if (!/^[0-9]+$/.test(digits)) return false;
  let sum = 0;
  let double = false;
  for (let i = digits.length - 1; i >= 0; i--) {
    let d = digits.charCodeAt(i) - 48;
    if (double) {
      d *= 2;
      if (d > 9) d -= 9;
    }
    sum += d;
    double = !double;
  }
  return sum % 10 === 0;
}

/** Add a scanned number to the text area's content on its own line, unless it is already there. */
export function appendSerial(text: string, serial: string): string {
  const s = serial.trim().toUpperCase();
  if (s === "") return text;
  if (parseSerials(text).includes(s)) return text;
  return text.trim() === "" ? `${s}\n` : `${text.replace(/\s+$/, "")}\n${s}\n`;
}
