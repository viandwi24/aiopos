// What became of the order a kiosk sent (PKG-02 review P2). The kiosk shows "Pesanan terkirim" and the number only
// after the server said `applied` (or `duplicate`, a resend it already has); a refusal is shown in words and the
// customer's cart comes back. While nothing is answered the screen says it is waiting, and says so plainly when the
// device is offline. Pure: answers in, a state out.

import { MODULE_KEY } from "./kiosk";

export type Outcome =
  | { kind: "waiting"; label: string; since: number }
  | { kind: "applied"; label: string }
  | { kind: "rejected"; code: string };

/** The answer of the server for one mutation, as the sync transport hands it over. */
export interface Answer {
  mutation: { type: string; payload: unknown };
  result: string;
  code?: string;
}

/** Codes the kiosk has words for (docs/specs/device-roles.md "Kios"); any other code is the generic message. */
export const REJECT_CODES = [
  "module_not_active",
  "qr_closed",
  "kiosk_pending_limit",
  "kiosk_rate_limited",
  "unknown_item",
  "invalid_selection",
  "invalid_payload",
  "role_not_allowed",
] as const;

export type RejectMessageKey = (typeof REJECT_CODES)[number] | "generic";

export function rejectKey(code: string | undefined): RejectMessageKey {
  return REJECT_CODES.find((c) => c === code) ?? "generic";
}

/** The outcome an answer brings for the order `orderId`, or null when it is not about that order. */
export function outcomeOf(a: Answer, orderId: string, label: string): Outcome | null {
  if (a.mutation.type !== "kiosk.order.submit") return null;
  const id = (a.mutation.payload as { id?: unknown } | null)?.id;
  if (id !== orderId) return null;
  switch (a.result) {
    case "applied":
    case "duplicate":
      return { kind: "applied", label };
    case "rejected":
      return { kind: "rejected", code: a.code ?? "" };
    case "needs_review":
      return { kind: "rejected", code: a.code ?? "needs_review" };
    default:
      return null; // `retry`: the server asks to wait; the sync loop sends it again
  }
}

/** After this long without an answer while online, the screen asks the customer to call staff. */
export const SLOW_MS = 30_000;

/** True when the screen should say "menunggu koneksi" (offline) rather than plain "mengirim". */
export function offlineWait(online: boolean): boolean {
  return !online;
}

/** True when waiting has gone on long enough to ask for staff. */
export function slow(o: Outcome, now: number): boolean {
  return o.kind === "waiting" && now - o.since >= SLOW_MS;
}

/** The order may be sent only when the module that receives it is on in this business (the local copy of the switch). */
export function canSend(activeModuleKeys: ReadonlyArray<string>): boolean {
  return activeModuleKeys.includes(MODULE_KEY);
}
