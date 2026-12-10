// Rules of the QRIS screen that do not need a browser (tested with bun test).
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import type { AdminIntent } from "./api.js";

const m = messages.payments;

export const MAX_NOTE = 200;
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function problemTextOf(problem: ApiProblem): string {
  return problemSentence(problem, m.errors, { forbidden: m.forbidden });
}

export function reasonText(reason: string): string {
  return m.orphans.reason[reason] ?? reason;
}

export function statusText(status: string): string {
  return m.intents.statusLabel[status] ?? status;
}

/** True when the text is an order id (UUID); anything else typed in the link form is read as a receipt number. */
export function isOrderId(ref: string): boolean {
  return UUID.test(ref.trim());
}

/** Checks a link form: an order id or receipt number, and a note within the limit. Null when fine. */
export function linkError(orderRef: string, note: string): string | null {
  const ref = orderRef.trim();
  if (ref === "" || ref.length > 64) return m.orphans.orderInvalid;
  if (note.trim().length > MAX_NOTE) return m.orphans.noteRequired;
  return null;
}

/** A note is required to mark money refunded outside the app. */
export function refundError(note: string): string | null {
  const n = note.trim();
  return n === "" || n.length > MAX_NOTE ? m.orphans.noteRequired : null;
}

/** The dev simulator buttons make sense for a mock intent still waiting, or closed (late money). */
export function canSimulate(it: Pick<AdminIntent, "provider_code" | "status">): boolean {
  return (it.provider_code === "mock" || it.provider_code === "mock2") && it.status !== "captured";
}
