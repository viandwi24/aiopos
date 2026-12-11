// Rules of the "Refund ke pelanggan via Piti" list (CORE-38): which rows can be retried, the tone of a status, the
// sentence for the empty reason, and the badge text. Kept out of the screen so `bun test` covers them.
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import type { ProviderRefund } from "./api.js";
import type { Tone } from "./rules.js";

const m = messages.piti.refunds;

/** Only `needs_attention` rows are retried (the server answers 409 `provider_refund_not_retryable` for the rest). */
export function canRetry(row: Pick<ProviderRefund, "status">): boolean {
  return row.status === "needs_attention";
}

export function refundTone(status: ProviderRefund["status"]): Tone {
  switch (status) {
    case "succeeded":
      return "success";
    case "needs_attention":
    case "failed":
      return "destructive";
    case "pending":
    case "queued":
      return "info";
    default:
      return "secondary";
  }
}

export function refundStatusLabel(status: string): string {
  return m.status[status] ?? status;
}

/** The server's own words for what went wrong, or a neutral line when it said nothing. */
export function refundReason(row: Pick<ProviderRefund, "last_error">): string {
  const text = (row.last_error ?? "").trim();
  return text === "" ? m.noReason : text;
}

/** Last eight characters of the refund id: enough for the owner to match it with a cashier refund. */
export function shortRef(id: string): string {
  return id.slice(-8);
}

/** The count for the badge: nothing for zero or an unknown number, "99+" from a hundred. */
export function badgeText(n: number): string | null {
  if (!Number.isFinite(n) || n <= 0) return null;
  return n > 99 ? "99+" : String(Math.trunc(n));
}

export function attentionLabel(n: number): string {
  return fill(m.navBadge, { n });
}

/** Failures list first, newest first within the same group (the server already sends newest first). */
export function sortRefunds(rows: ProviderRefund[]): ProviderRefund[] {
  return rows
    .map((r, i) => ({ r, i }))
    .sort((a, b) => Number(canRetry(b.r)) - Number(canRetry(a.r)) || a.i - b.i)
    .map((x) => x.r);
}
