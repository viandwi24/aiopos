// The queue (PKG-02, docs/specs/device-roles.md "Layar antrean"). Pure pieces: what number a receipt shows on the
// screen, where an order stands on the board, the board a screen shows (and how it keeps the last good one when the
// network drops), and the `queue.update` mutation the cashier queues. The number rule is the server's
// (`queueNumber` in apps/api/internal/core/devices/queue.go): the same function twice, one test vector each.

import type { NewMutation } from "@pos/sync";
import type { QueueBoard, QueueEntry } from "../api/display";

export type QueueStatus = "preparing" | "ready" | "done";

/** "KMG-K1-261206-0042" -> "K1-0042". Anything else is shown as it is. */
export function queueNumber(receiptNumber: string): string {
  const parts = receiptNumber.split("-");
  return parts.length >= 4 ? `${parts[1]}-${parts[parts.length - 1]}` : receiptNumber;
}

export const EMPTY_BOARD: QueueBoard = { preparing: [], ready: [] };

/** Where an order stands on a board: `preparing`, `ready`, or null when it is not on it (not queued, or taken). */
export function standing(board: QueueBoard | null, receiptNumber: string): "preparing" | "ready" | null {
  if (!board) return null;
  const n = queueNumber(receiptNumber);
  if (board.ready.some((e) => e.number === n)) return "ready";
  if (board.preparing.some((e) => e.number === n)) return "preparing";
  return null;
}

const byTime = (a: QueueEntry, b: QueueEntry): number =>
  a.since.localeCompare(b.since) || a.number.localeCompare(b.number);

/** The board as the screen lists it: oldest first, so the one waiting longest is at the top. */
export function sorted(board: QueueBoard): QueueBoard {
  return { preparing: [...board.preparing].sort(byTime), ready: [...board.ready].sort(byTime) };
}

/** The screen's state: the last board it got, and whether the latest try failed (shown as a small "offline" note). */
export interface QueueView {
  board: QueueBoard;
  stale: boolean;
  /** `Date.now()` of the last good board, 0 before the first. */
  at: number;
}

export const QUEUE_START: QueueView = { board: EMPTY_BOARD, stale: false, at: 0 };

/** A poll answered (board) or did not (null): a failed poll keeps the old board and marks it stale. */
export function afterPoll(prev: QueueView, board: QueueBoard | null, now: number): QueueView {
  return board ? { board: sorted(board), stale: false, at: now } : { ...prev, stale: true };
}

/** Poll every 15 seconds; a `change` signal polls at once (the signal carries no data). */
export const QUEUE_POLL_MS = 15_000;

/** `queue.update`: a new event each time, never an edit (hard rule 3). `id` and `eventId` are UUIDv7s. */
export function queueMutation(
  orderId: string,
  status: QueueStatus,
  actorId: string,
  eventId: string,
): NewMutation {
  return {
    type: "queue.update",
    actor_id: actorId,
    payload: { event_id: eventId, order_id: orderId, status },
  };
}
