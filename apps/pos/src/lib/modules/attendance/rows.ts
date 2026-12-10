// Local rows of the module staff.attendance as the server's pull sends them (docs/specs/modules/staff-attendance.md,
// "Sinkron"): who is clocked in (one row per staff member, id = the membership) and the settings (id = the business).

import type { Change, LocalStore, Row } from "@pos/sync";
import type { Data, ModuleApply, Put } from "../apply.js";

export const ATTENDANCE_KEY = "staff.attendance";
export const STATUS_TABLE = "staff_attendance_status";
export const SETTINGS_TABLE = "staff_attendance_settings";
export const ATTENDANCE_TABLES = [STATUS_TABLE, SETTINGS_TABLE];

export type AttendanceStatus = "in" | "break" | "out";

export interface StatusRow extends Row {
  name: string;
  status: AttendanceStatus;
  /** When the status began (clock-in, break start, or the last clock-out); null when the staff member never clocked. */
  since: string | null;
  /** Today's shift in business-local "HH:MM". */
  shift_start: string | null;
  shift_end: string | null;
  archived_at: string | null;
}

export interface SettingsRow extends Row {
  late_tolerance_min: number;
  early_tolerance_min: number;
  breaks_enabled: boolean;
  /** Allowed distance from the outlet in metres; the server compares it with the distance this tablet sends. */
  radius_m: number;
  /** Coordinates of this tablet's outlet; null when the outlet has none (the location is not checked). */
  outlet_latitude: number | null;
  outlet_longitude: number | null;
  archived_at: string | null;
}

const text = (v: unknown): string | null => (typeof v === "string" && v !== "" ? v : null);
const coord = (v: unknown, max: number): number | null =>
  typeof v === "number" && Number.isFinite(v) && Math.abs(v) <= max ? v : null;
const int = (v: unknown, fallback: number): number =>
  typeof v === "number" && Number.isSafeInteger(v) && v >= 0 ? v : fallback;

export function statusRow(id: string, d: Data): StatusRow | null {
  const name = text(d.name);
  const status = d.status === "in" || d.status === "break" || d.status === "out" ? d.status : null;
  if (!name || !status) return null;
  return {
    id,
    name,
    status,
    since: text(d.since),
    shift_start: text(d.shift_start),
    shift_end: text(d.shift_end),
    archived_at: null,
  };
}

export function settingsRow(id: string, d: Data): SettingsRow {
  return {
    id,
    late_tolerance_min: int(d.late_tolerance_min, 10),
    early_tolerance_min: int(d.early_tolerance_min, 10),
    breaks_enabled: d.breaks_enabled === true,
    radius_m: int(d.radius_m, 100),
    outlet_latitude: coord(d.outlet_latitude, 90),
    outlet_longitude: coord(d.outlet_longitude, 180),
    archived_at: null,
  };
}

export async function applyAttendanceChange(
  store: LocalStore,
  c: Change,
  id: string,
  data: Data | null,
  stamp: string,
  put: Put,
): Promise<ModuleApply> {
  if (c.entity !== "staff_attendance_status" && c.entity !== "staff_attendance_settings") return "unknown";
  const table = c.entity === "staff_attendance_status" ? STATUS_TABLE : SETTINGS_TABLE;
  if (c.op === "archive") {
    // The row stays (the store has no delete); the screen skips archived rows.
    put(table, { ...((await store.get(table, id)) ?? { id }), id, archived_at: stamp });
    return "ok";
  }
  if (!data) return "bad";
  const row = table === STATUS_TABLE ? statusRow(id, data) : settingsRow(id, data);
  if (!row) return "bad";
  put(table, row);
  return "ok";
}
