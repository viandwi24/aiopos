// Receipt number made on the device: `{outlet code}-{device code}-{YYMMDD}-{seq}`, for example
// `KMG-K1-261206-0042` (docs/specs/sales.md CORE-11 rule 5). The sequence restarts every day per device.
// Two devices never collide because the device code is part of the number; one device never repeats
// because the next number is one above the highest it already used today.

export interface NumberParts {
  outlet: string;
  device: string;
  /** YYMMDD in the business time zone. */
  date: string;
  seq: number;
}

const PATTERN = /^([A-Z]{2,5})-(K\d{1,3})-(\d{6})-(\d{4,})$/;

/** `YYMMDD` of an instant as the business sees it (a late sale at 00.30 belongs to the new day). */
export function dayStamp(at: Date, timeZone: string): string {
  const parts = new Intl.DateTimeFormat("en-GB", {
    timeZone,
    year: "2-digit",
    month: "2-digit",
    day: "2-digit",
  }).formatToParts(at);
  const pick = (type: string): string => parts.find((p) => p.type === type)?.value ?? "";
  return `${pick("year")}${pick("month")}${pick("day")}`;
}

export function formatReceiptNumber(p: NumberParts): string {
  return `${p.outlet}-${p.device}-${p.date}-${String(p.seq).padStart(4, "0")}`;
}

export function parseReceiptNumber(number: string): NumberParts | null {
  const m = PATTERN.exec(number);
  if (!m) return null;
  return { outlet: m[1] ?? "", device: m[2] ?? "", date: m[3] ?? "", seq: Number(m[4]) };
}

/** The number after the highest one already used by this device today; 0001 on a fresh day. */
export function nextReceiptNumber(
  used: Iterable<string>,
  ids: { outlet: string; device: string },
  now: Date,
  timeZone: string,
): string {
  const date = dayStamp(now, timeZone);
  let highest = 0;
  for (const number of used) {
    const p = parseReceiptNumber(number);
    if (p && p.outlet === ids.outlet && p.device === ids.device && p.date === date) {
      highest = Math.max(highest, p.seq);
    }
  }
  return formatReceiptNumber({ ...ids, date, seq: highest + 1 });
}
