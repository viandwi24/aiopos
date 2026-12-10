// The map point of a shop (G2): the owner types a latitude and a longitude (or takes them from the browser's location) and the
// public page links to a map search for them. No map SDK, no key: a plain link.

/** The link of "Buka di peta" for a point. Coordinates are plain decimal numbers, so nothing needs escaping. */
export function mapUrl(lat: number, lng: number): string {
  return `https://www.google.com/maps/search/?api=1&query=${lat},${lng}`;
}

/** A coordinate as the owner types it ("-6,9175" and "-6.9175" both work). Empty is null; anything outside the range is "invalid". */
export function parseCoordinate(text: string, limit: 90 | 180): number | null | "invalid" {
  const t = text.trim().replace(",", ".");
  if (t === "") return null;
  if (!/^-?\d{1,3}(\.\d{1,9})?$/.test(t)) return "invalid";
  const n = Number(t);
  return Number.isFinite(n) && Math.abs(n) <= limit ? n : "invalid";
}

/** A coordinate for an input: at most 6 decimals (about 10 cm), without trailing noise. */
export function coordinateText(n: number | null | undefined): string {
  return n === null || n === undefined ? "" : String(Math.round(n * 1e6) / 1e6);
}
