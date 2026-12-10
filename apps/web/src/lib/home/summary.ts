// Pure helpers of the "Hari ini" home: the business-local day, the change against another day, and how the
// tablets are doing. Amounts are read from the server; nothing here adds rupiah up.

import type { Schemas } from "@pos/contracts";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";

type Device = Schemas["Device"];

const m = messages.home;

/** "2026-12-09" for the day it is now in `timeZone` (the business zone, not the browser's). */
export function dayIn(timeZone: string, now: Date = new Date()): string {
  try {
    return new Intl.DateTimeFormat("en-CA", {
      timeZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    }).format(now);
  } catch {
    return new Intl.DateTimeFormat("en-CA", {
      timeZone: "Asia/Jakarta",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    }).format(now);
  }
}

/** The day `days` before a `YYYY-MM-DD` day (calendar arithmetic, no zone involved). */
export function daysBefore(day: string, days: number): string {
  const at = new Date(`${day}T12:00:00Z`);
  at.setUTCDate(at.getUTCDate() - days);
  return at.toISOString().slice(0, 10);
}

/** "Rabu, 9 Des 2026" (DESIGN 4) for a `YYYY-MM-DD` day. */
export function longDay(day: string): string {
  const at = new Date(`${day}T12:00:00Z`);
  if (Number.isNaN(at.getTime())) return day;
  return at.toLocaleDateString("id-ID", {
    weekday: "long",
    day: "numeric",
    month: "short",
    year: "numeric",
    timeZone: "UTC",
  });
}

export type Direction = "up" | "down" | "flat";

export interface Trend {
  direction: Direction;
  /** "+12,4%", "−3%" (U+2212, DESIGN 2.3), "0%". */
  text: string;
}

/**
 * The change of `now` against `before` in percent with one decimal, or null when there is nothing to compare
 * with (before is 0). A display figure only; it is never stored or summed.
 */
export function trend(now: number, before: number): Trend | null {
  if (before <= 0) return null;
  const tenths = Math.round(((now - before) * 1000) / before);
  if (tenths === 0) return { direction: "flat", text: "0%" };
  const abs = Math.abs(tenths);
  const whole = Math.floor(abs / 10);
  const frac = abs % 10;
  const body = frac === 0 ? `${whole}` : `${whole},${frac}`;
  return tenths > 0 ? { direction: "up", text: `+${body}%` } : { direction: "down", text: `−${body}%` };
}

export interface DeviceHealth {
  active: number;
  idle: number;
  /** Active tablets that still hold sales not sent to the server. */
  unsynced: number;
  pendingTotal: number;
}

export function deviceHealth(devices: readonly Device[]): DeviceHealth {
  const active = devices.filter((d) => d.status === "active");
  return {
    active: active.length,
    idle: active.filter((d) => d.idle).length,
    unsynced: active.filter((d) => d.pending_mutations > 0).length,
    pendingTotal: active.reduce((sum, d) => sum + d.pending_mutations, 0),
  };
}

/** "Selamat pagi" by the hour in the business zone. */
export function greeting(timeZone: string, now: Date = new Date()): string {
  let hour = 9;
  try {
    hour = Number(
      new Intl.DateTimeFormat("en-GB", { timeZone, hour: "2-digit", hourCycle: "h23" }).format(now),
    );
  } catch {
    // Unknown zone: a neutral morning greeting.
  }
  if (hour < 11) return m.greeting.morning;
  if (hour < 15) return m.greeting.noon;
  if (hour < 19) return m.greeting.afternoon;
  return m.greeting.evening;
}

/** A note when the server says some tablets have not sent everything yet, so today's figures may still grow. */
export function notSyncedText(devices: readonly string[] | undefined): string | null {
  const n = devices?.length ?? 0;
  return n === 0 ? null : fill(m.notSynced, { n });
}
