// Rupiah typed by a person -> integer rupiah (Money in the API). Dots group thousands, no decimals.
const MAX_RUPIAH = 999_999_999_999;

/** `15000`, `15.000`, `Rp 15.000` give 15000. Anything else (comma, letters, `1.5`, negative) gives null. */
export function parseRupiah(input: string): number | null {
  const cleaned = input.trim().replace(/^rp\.?\s*/i, "");
  if (!/^\d+$/.test(cleaned) && !/^\d{1,3}(\.\d{3})+$/.test(cleaned)) return null;
  const value = Number(cleaned.replaceAll(".", ""));
  return Number.isSafeInteger(value) && value <= MAX_RUPIAH ? value : null;
}

/** Empty text means "not given" (undefined); invalid text is null. */
export function parseOptionalRupiah(input: string): number | null | undefined {
  return input.trim() === "" ? undefined : parseRupiah(input);
}
