import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import type { Device } from "./api.js";

const m = messages.devices;

/** "Terakhir terlihat" in words. A device that never called in says so. */
export function lastSeenText(lastSeenAt: string | null | undefined, now: number): string {
  if (!lastSeenAt) return m.lastSeen.never;
  const minutes = Math.floor((now - Date.parse(lastSeenAt)) / 60_000);
  if (minutes < 1) return m.lastSeen.justNow;
  if (minutes < 60) return fill(m.lastSeen.minutes, { n: minutes });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return fill(m.lastSeen.hours, { n: hours });
  return fill(m.lastSeen.days, { n: Math.floor(hours / 24) });
}

/** The later of the last push and the last pull, or null when the tablet never synced. */
export function lastSyncAt(device: Pick<Device, "last_push_at" | "last_pull_at">): string | null {
  const times = [device.last_push_at, device.last_pull_at].flatMap((t) => (t ? [t] : []));
  if (times.length === 0) return null;
  return times.reduce((a, b) => (Date.parse(a) >= Date.parse(b) ? a : b));
}

/** The line under an idle tablet: how long the limit is and when it last synced. */
export function idleNotice(device: Device, idleAfterDays: number, now: number): string {
  const at = lastSyncAt(device);
  return fill(m.idle.notice, {
    days: idleAfterDays,
    last: at ? lastSeenText(at, now).toLowerCase() : m.idle.neverSynced,
  });
}

/** The line under a tablet that may have been paired again; it names the newer tablet when it is in the list. */
export function reinstalledNotice(device: Device, all: readonly Device[]): string | null {
  if (!device.replaced_by_device_id) return null;
  const newer = all.find((d) => d.id === device.replaced_by_device_id);
  return newer ? fill(m.reinstalled.notice, { code: newer.code }) : m.reinstalled.noticeNoCode;
}

/** The one-line summary above the table, or null when no tablet is idle. */
export function idleSummary(devices: readonly Device[]): string | null {
  const n = devices.filter((d) => d.idle).length;
  if (n === 0) return null;
  return n === 1 ? m.idle.summaryOne : fill(m.idle.summaryMany, { n });
}

/** Milliseconds left before the code expires, never below zero. */
export function msLeft(expiresAt: string, now: number): number {
  return Math.max(0, Date.parse(expiresAt) - now);
}

/** `m:ss` for a countdown. */
export function countdown(ms: number): string {
  const total = Math.ceil(ms / 1000);
  const minutes = Math.floor(total / 60);
  const seconds = total % 60;
  return `${minutes}:${String(seconds).padStart(2, "0")}`;
}

/** Six digits are easier to read to someone in two groups: 482 913. */
export function groupCode(code: string): string {
  return code.length === 6 ? `${code.slice(0, 3)} ${code.slice(3)}` : code;
}
