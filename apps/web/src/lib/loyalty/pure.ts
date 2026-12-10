// Pure helpers of the loyalty admin screens: no screen, no network. Money and percentages stay integers.

/** Bit 0 = Monday ... bit 6 = Sunday; 127 = every day. */
export const ALL_DAYS = 127;

export const hasDay = (mask: number, day: number): boolean => (mask & (1 << day)) !== 0;
export const toggleDay = (mask: number, day: number): number => mask ^ (1 << day);

/** "HH:MM" to minutes since midnight; null for empty or invalid text. */
export function parseTime(text: string): number | null {
  const m = /^(\d{1,2}):(\d{2})$/.exec(text.trim());
  if (!m) return null;
  const h = Number(m[1]);
  const min = Number(m[2]);
  if (h > 24 || min > 59 || (h === 24 && min > 0)) return null;
  return h * 60 + min;
}

export function formatTime(minute: number | null): string {
  if (minute === null) return "";
  const h = String(Math.floor(minute / 60)).padStart(2, "0");
  const m = String(minute % 60).padStart(2, "0");
  return `${h}:${m}`;
}

/** Whole non-negative rupiah or count from typed text ("10.000" and "10000" both work); null when invalid. */
export function parseWhole(text: string): number | null {
  const t = text.trim().replace(/\./g, "");
  if (!/^\d{1,12}$/.test(t)) return null;
  const n = Number(t);
  return Number.isSafeInteger(n) ? n : null;
}

/** A decimal with at most `places` digits after the comma or dot, as an integer of 10^-places ("1,5" -> 15000 for 4). */
export function parseScaled(text: string, places: number): number | null {
  const m = /^(\d{1,6})(?:[.,](\d{1,6}))?$/.exec(text.trim());
  if (!m) return null;
  const frac = m[2] ?? "";
  if (frac.length > places) return null;
  return Number(m[1]) * 10 ** places + Number(frac.padEnd(places, "0") || "0");
}

/** Basis points as a percent text: 5000 -> "50", 750 -> "7,5". */
export function bpToPercent(bp: number): string {
  const whole = Math.floor(bp / 100);
  const frac = bp % 100;
  if (frac === 0) return String(whole);
  return `${whole},${String(frac).padStart(2, "0").replace(/0$/, "")}`;
}

/** The multiplier (basis points, 10000 = 1x) as text: 12500 -> "1,25". */
export function multiplierText(bp: number): string {
  const whole = Math.floor(bp / 10000);
  const frac = bp % 10000;
  if (frac === 0) return String(whole);
  return `${whole},${String(frac).padStart(4, "0").replace(/0+$/, "")}`;
}

/** The tiers "Isi tingkat contoh" adds in one tap. */
export const SAMPLE_TIERS: ReadonlyArray<{ name: string; min_points: number; earn_multiplier_bp: number }> = [
  { name: "Perunggu", min_points: 0, earn_multiplier_bp: 10000 },
  { name: "Perak", min_points: 500, earn_multiplier_bp: 11000 },
  { name: "Emas", min_points: 2000, earn_multiplier_bp: 12500 },
];
