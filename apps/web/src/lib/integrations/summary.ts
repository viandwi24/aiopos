import { messages } from "#lib";
import type { Delivery, Webhook } from "./api.js";

const w = messages.integrations.webhooks;

/** Labels of the keys the server offers (`GET /integrations/options`), falling back to the raw key. */
export function labelOf(options: readonly { key: string; label: string }[], key: string): string {
  return options.find((o) => o.key === key)?.label ?? key;
}

/** Comma list of labels, for a table cell. */
export function labelList(
  options: readonly { key: string; label: string }[],
  keys: readonly string[],
): string {
  return keys.map((k) => labelOf(options, k)).join(", ");
}

/** The status chip of an endpoint: switched off by hand, or by the server after many failures. */
export function webhookState(hook: Pick<Webhook, "status" | "disabled_reason">): {
  label: string;
  variant: "success" | "secondary" | "warning";
} {
  if (hook.status === "active") return { label: w.active, variant: "success" };
  if (hook.disabled_reason === "auto_failures") return { label: w.disabledAuto, variant: "warning" };
  return { label: w.disabledManual, variant: "secondary" };
}

/** One sentence for the last result of a delivery: the HTTP status, or why it never got an answer. */
export function lastResult(d: Pick<Delivery, "last_status_code" | "last_error" | "status">): string {
  if (d.last_status_code !== null) return `HTTP ${d.last_status_code}`;
  if (d.last_error) return w.reasons[d.last_error] ?? d.last_error;
  return d.status === "pending" ? "" : "-";
}

/** A delivery can be sent again by hand unless it is waiting for its turn. */
export function canResend(d: Pick<Delivery, "status">): boolean {
  return d.status !== "pending";
}

/** The rate limit field: empty means the default (not sent), otherwise a whole number the server checks. */
export function parseLimit(text: string): { ok: true; value: number | undefined } | { ok: false } {
  const t = text.trim();
  if (t === "") return { ok: true, value: undefined };
  if (!/^\d{1,5}$/.test(t)) return { ok: false };
  const n = Number(t);
  return n >= 10 && n <= 1200 ? { ok: true, value: n } : { ok: false };
}
