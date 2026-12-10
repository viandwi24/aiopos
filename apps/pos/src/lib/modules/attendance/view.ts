// What the attendance screen shows, as plain functions of the local rows (no store, no clock of their own).

import type { SettingsRow, StatusRow } from "./rows.js";

export type ClockKind = "clock_in" | "clock_out" | "break_start" | "break_end";

/**
 * The buttons a staff member sees, main action first. Out: only clock in. In: clock out (and the break, when
 * the owner switched breaks on). On a break: end the break first; clocking out is still possible.
 */
export function actionsFor(status: StatusRow["status"] | undefined, breaksEnabled: boolean): ClockKind[] {
  if (!status || status === "out") return ["clock_in"];
  if (status === "break") return ["break_end", "clock_out"];
  return breaksEnabled ? ["clock_out", "break_start"] : ["clock_out"];
}

/** The status a kind leads to. */
export function statusAfter(kind: ClockKind): StatusRow["status"] {
  if (kind === "clock_in" || kind === "break_end") return "in";
  if (kind === "break_start") return "break";
  return "out";
}

/** "08.03" in the business zone; "" for no moment. */
export function clockText(iso: string | null | undefined, timeZone: string): string {
  if (!iso) return "";
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return "";
  const p = new Intl.DateTimeFormat("en-GB", {
    timeZone,
    hourCycle: "h23",
    hour: "2-digit",
    minute: "2-digit",
  }).format(at);
  return p.replace(":", ".");
}

/** Who is in right now (in or on a break), by name; archived rows and a stale open status are left out. */
export function presentNow(rows: ReadonlyArray<StatusRow>, now: Date): StatusRow[] {
  // The server turns a status that is older than 16 hours into "out" itself; this only guards a tablet that never pulled.
  const limit = 16 * 3600 * 1000;
  return rows
    .filter((r) => !r.archived_at && r.status !== "out")
    .filter((r) => !r.since || now.getTime() - Date.parse(r.since) <= limit)
    .sort((a, b) => a.name.localeCompare(b.name, "id"));
}

export function breaksEnabled(rows: ReadonlyArray<SettingsRow>): boolean {
  return rows.some((r) => !r.archived_at && r.breaks_enabled);
}
