// What the kitchen screen shows, as plain functions of the local rows and the clock (no Svelte, tested in view.test.ts).

import type { StationRow, TicketRow } from "./rows.js";

/** A ticket that stayed `ready` longer than this is hidden from the screen (spec "Batas yang diketahui"). */
export const HIDE_READY_AFTER_MS = 60 * 60 * 1000;

export type Urgency = "ok" | "late" | "very_late";

export function elapsedSeconds(since: string, now: Date): number {
  const t = Date.parse(since);
  if (Number.isNaN(t)) return 0;
  return Math.max(0, Math.floor((now.getTime() - t) / 1000));
}

/** Normal until the station's limit, yellow from it, red from twice it. */
export function urgency(seconds: number, lateAfterMin: number): Urgency {
  const limit = Math.max(1, lateAfterMin) * 60;
  if (seconds >= limit * 2) return "very_late";
  if (seconds >= limit) return "late";
  return "ok";
}

/** `7:32`, or `1:05:09` after an hour: a clock a cook reads at a glance. */
export function formatElapsed(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(s % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}

export interface Board {
  waiting: TicketRow[];
  ready: TicketRow[];
}

const isLive = (t: TicketRow): boolean => !t.archived_at && Boolean(t.station_id) && Array.isArray(t.lines);

/** Live tickets of one station (null: all), oldest first; ready ones apart, and the very old ready ones gone. */
export function board(tickets: ReadonlyArray<TicketRow>, stationId: string | null, now: Date): Board {
  const mine = tickets
    .filter((t) => isLive(t) && (stationId === null || t.station_id === stationId))
    .sort((a, b) => a.created_at.localeCompare(b.created_at) || a.id.localeCompare(b.id));
  return {
    waiting: mine.filter((t) => t.status === "new"),
    ready: mine.filter(
      (t) =>
        t.status === "ready" && now.getTime() - Date.parse(t.ready_at ?? t.created_at) < HIDE_READY_AFTER_MS,
    ),
  };
}

/** Stations in the order the owner set (default first on a tie), without the archived ones. */
export function liveStations(stations: ReadonlyArray<StationRow>): StationRow[] {
  return stations
    .filter((s) => !s.archived_at && s.name !== "")
    .sort((a, b) => a.sort - b.sort || a.name.localeCompare(b.name));
}

/** Number of live new tickets per station id, for the tab badges. */
export function waitingByStation(tickets: ReadonlyArray<TicketRow>): Map<string, number> {
  const out = new Map<string, number>();
  for (const t of tickets)
    if (isLive(t) && t.status === "new") out.set(t.station_id, (out.get(t.station_id) ?? 0) + 1);
  return out;
}

/** A ticket is an addition when the same order had an earlier ticket for that station on this device. */
export function isAddition(t: TicketRow, all: ReadonlyArray<TicketRow>): boolean {
  if (t.resend) return false;
  return all.some(
    (o) =>
      o.id !== t.id && o.order_id === t.order_id && !o.resend && o.created_at.localeCompare(t.created_at) < 0,
  );
}
