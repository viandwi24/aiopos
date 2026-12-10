// The sync indicator (CORE-33 rule 2): always one of Synced, Pending (with a count), or Offline.
// `deriveStatus` is a pure function so the rules can be tested without a clock or a network.
import type { TransportErrorKind } from "./transport";

export type SyncKind = "synced" | "pending" | "offline";

export interface SyncStatus {
  /** What the indicator shows. Offline wins over pending; the count is still in `pending`. */
  kind: SyncKind;
  /** Mutations not yet confirmed by the server. */
  pending: number;
  online: boolean;
  syncing: boolean;
  /** Pending for more than `stallAfterMs` while online: show the warning. */
  stalled: boolean;
  /**
   * Device-clock time (ms) of the oldest mutation still waiting, or null. With `staleQueue` it tells how long
   * (Safari may delete a site's data after 7 days unused, issue #128).
   */
  oldestPendingMs: number | null;
  /**
   * The oldest waiting mutation is older than `staleAfterMs` (24 hours, assumed, to confirm), online or not.
   * Unlike `stalled` it counts the time spent offline: sales this old are what a browser may still throw away.
   */
  staleQueue: boolean;
  /** Mutations the server rejected; they stay on the device for review. */
  needsReview: number;
  lastSyncAt: string | null;
  lastError: TransportErrorKind | null;
  /** The server does not accept this device's token (revoked). Pull stops; push may still be accepted. */
  deviceRejected: boolean;
  /** The browser lost the local database and it was set up again. Show "local data lost" until acknowledged. */
  dataLost: boolean;
  /** Device clock minus server clock is wrong by more than `clockWarnMs`: ask the user to fix the clock. */
  clockSkewMs: number;
  clockWarning: boolean;
}

export interface StatusInput {
  pending: number;
  /** Device-clock time (ms) of the oldest mutation still in the outbox. */
  oldestPendingMs: number | null;
  needsReview: number;
  online: boolean;
  /** Device-clock time (ms) when the device last became online. */
  onlineSinceMs: number | null;
  syncing: boolean;
  lastSyncAt: string | null;
  lastError: TransportErrorKind | null;
  deviceRejected: boolean;
  dataLost: boolean;
  clockSkewMs: number;
  nowMs: number;
}

export const STALL_AFTER_MS = 5 * 60_000;
export const CLOCK_WARN_MS = 10 * 60_000;
/** Assumed, to confirm (docs/PROJECT.md): a sale waiting longer than a day gets a clear warning. */
export const STALE_QUEUE_AFTER_MS = 24 * 3_600_000;

export function deriveStatus(
  i: StatusInput,
  limits: { stallAfterMs: number; clockWarnMs: number; staleAfterMs?: number } = {
    stallAfterMs: STALL_AFTER_MS,
    clockWarnMs: CLOCK_WARN_MS,
  },
): SyncStatus {
  // A device that was offline for hours has old mutations, but "stuck" only counts from when it could send.
  const waitingSince = Math.max(i.oldestPendingMs ?? i.nowMs, i.onlineSinceMs ?? i.nowMs);
  const stalled = i.online && i.pending > 0 && i.nowMs - waitingSince > limits.stallAfterMs;
  const staleAfterMs = limits.staleAfterMs ?? STALE_QUEUE_AFTER_MS;
  const staleQueue =
    i.pending > 0 && i.oldestPendingMs !== null && i.nowMs - i.oldestPendingMs > staleAfterMs;
  const kind: SyncKind = !i.online ? "offline" : i.pending > 0 ? "pending" : "synced";
  return {
    kind,
    pending: i.pending,
    online: i.online,
    syncing: i.syncing,
    stalled,
    oldestPendingMs: i.pending > 0 ? i.oldestPendingMs : null,
    staleQueue,
    needsReview: i.needsReview,
    lastSyncAt: i.lastSyncAt,
    lastError: i.lastError,
    deviceRejected: i.deviceRejected,
    dataLost: i.dataLost,
    clockSkewMs: i.clockSkewMs,
    clockWarning: Math.abs(i.clockSkewMs) > limits.clockWarnMs,
  };
}

/** Retry delay: 1s, 2s, 4s ... capped, with up to 25% jitter so many tablets do not retry together. */
export function backoffMs(attempt: number, capMs = 60_000, random: () => number = Math.random): number {
  const base = Math.min(capMs, 1000 * 2 ** Math.max(0, attempt - 1));
  return Math.round(base * (1 + 0.25 * random()));
}
