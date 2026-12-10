// "3 jam lalu" for the oldest sale that has not reached the server (stale-queue warning, issue #128).
import { STALE_QUEUE_AFTER_MS, type SyncStatus } from "@pos/sync";

export function waitingAge(oldestMs: number, nowMs: number): { unit: "hours" | "days"; value: number } {
  const hours = Math.max(1, Math.floor((nowMs - oldestMs) / 3_600_000));
  return hours >= 48 ? { unit: "days", value: Math.floor(hours / 24) } : { unit: "hours", value: hours };
}

/**
 * Should the warning show now? The engine only recomputes its status when something happens (a sync try, a sale),
 * so a tablet that sits idle would never cross 24 hours by itself: the screen asks again with its own clock.
 */
export function isStale(
  status: Pick<SyncStatus, "pending" | "oldestPendingMs" | "staleQueue">,
  nowMs: number,
  staleAfterMs: number = STALE_QUEUE_AFTER_MS,
): boolean {
  if (status.staleQueue) return true;
  return (
    status.pending > 0 && status.oldestPendingMs !== null && nowMs - status.oldestPendingMs > staleAfterMs
  );
}
