// Moments shown in the business zone (DESIGN 4: "9 Des 2026", time "19.42", 24 hours). The browser's own zone is
// never used: an owner abroad still sees the shop's clock.

function safeZone(timeZone: string): string {
  try {
    new Intl.DateTimeFormat("en-US", { timeZone }).format(0);
    return timeZone;
  } catch {
    return "Asia/Jakarta";
  }
}

function parts(iso: string, timeZone: string) {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return null;
  const fmt = new Intl.DateTimeFormat("en-GB", {
    timeZone: safeZone(timeZone),
    year: "numeric",
    month: "numeric",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
  const get = (type: string) => fmt.formatToParts(at).find((p) => p.type === type)?.value ?? "";
  return {
    year: get("year"),
    month: Number(get("month")),
    day: Number(get("day")),
    hour: get("hour"),
    minute: get("minute"),
  };
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"];

/** "19.42" in the business zone; "" for a value that is not a moment. */
export function clockIn(iso: string | null | undefined, timeZone: string): string {
  if (!iso) return "";
  const p = parts(iso, timeZone);
  return p ? `${p.hour}.${p.minute}` : "";
}

/** "9 Des 2026" in the business zone. */
export function dateIn(iso: string | null | undefined, timeZone: string): string {
  if (!iso) return "";
  const p = parts(iso, timeZone);
  return p ? `${p.day} ${MONTHS[p.month - 1] ?? ""} ${p.year}` : "";
}

/** "9 Des 2026 19.42" in the business zone. */
export function dateTimeIn(iso: string | null | undefined, timeZone: string): string {
  if (!iso) return "";
  const date = dateIn(iso, timeZone);
  return date ? `${date} ${clockIn(iso, timeZone)}` : "";
}

/** True for a `YYYY-MM-DD` text that is a real calendar day. */
export function isDay(text: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(text)) return false;
  const at = new Date(`${text}T12:00:00Z`);
  return !Number.isNaN(at.getTime()) && at.toISOString().slice(0, 10) === text;
}
