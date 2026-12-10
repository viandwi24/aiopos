// Times on the cashier screen (DESIGN.md section 4): 24-hour, a dot between hour and minute, in the business time zone.

/** `08.05` for an ISO time; empty for something that is not a time. */
export function formatClock(iso: string | null | undefined, timeZone: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  try {
    const parts = new Intl.DateTimeFormat("en-GB", {
      timeZone,
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    }).formatToParts(d);
    const get = (type: string) => parts.find((p) => p.type === type)?.value ?? "";
    return `${get("hour")}.${get("minute")}`;
  } catch {
    return "";
  }
}
