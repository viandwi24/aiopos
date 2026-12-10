// The audit log viewer (CORE-35): readable action names, who did it, where, and the filter sent to
// `GET /audit-log`. Words come from messages.data; this file only decides which one.
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { daysBefore } from "../home/summary.js";
import { isDay } from "../time.js";
import type { AuditEntry, AuditQuery } from "./api.js";

const m = messages.data.audit;

/** The actions offered in the filter, in the order of the label table. */
export const KNOWN_ACTIONS: readonly string[] = Object.keys(m.actions);

/** "Pengaturan usaha diubah" for a known action, the code itself for one this screen does not know yet. */
export function actionLabel(action: string): string {
  return m.actions[action] ?? action;
}

/** Who did it: the member, the support team, or the system (no member, no device). */
export function actorLabel(entry: AuditEntry): string {
  if (entry.actor_name) return entry.actor_name;
  if (entry.action.startsWith("support_access.used")) return m.support;
  if (entry.device_name) return entry.device_name;
  return m.system;
}

/** Where it happened: outlet and device when known, else the whole business. */
export function whereLabel(entry: AuditEntry, manyOutlets: boolean): string {
  const parts: string[] = [];
  if (entry.outlet_name && manyOutlets) parts.push(entry.outlet_name);
  if (entry.device_name && entry.actor_name) parts.push(entry.device_name);
  if (parts.length === 0) return entry.outlet_name ?? m.business;
  return parts.join(" · ");
}

/** The details as "key: value" lines, nested objects as JSON. Never more than the server sent. */
export function detailLines(data: Record<string, unknown>): string[] {
  return Object.entries(data).map(([k, v]) => `${k}: ${typeof v === "string" ? v : JSON.stringify(v)}`);
}

export interface AuditFilter {
  from: string;
  to: string;
  action: string;
  actor: string;
  outlet: string;
}

/** The last thirty business days, everything else open. */
export function defaultAuditFilter(today: string): AuditFilter {
  return { from: daysBefore(today, 29), to: today, action: "", actor: "", outlet: "" };
}

export function isAuditFiltered(f: AuditFilter, today: string): boolean {
  const d = defaultAuditFilter(today);
  return f.from !== d.from || f.to !== d.to || f.action !== "" || f.actor !== "" || f.outlet !== "";
}

/** The query of `GET /audit-log`, or the reason it cannot be sent. */
export function auditQuery(f: AuditFilter): { ok: true; query: AuditQuery } | { ok: false; error: string } {
  if (f.from && f.to && isDay(f.from) && isDay(f.to) && f.to < f.from)
    return { ok: false, error: m.filters.badRange };
  const query: AuditQuery = {};
  if (isDay(f.from)) query.from = f.from;
  if (isDay(f.to)) query.to = f.to;
  if (f.action) query.action = f.action;
  if (f.actor) query.actor_id = f.actor;
  if (f.outlet) query.outlet_id = f.outlet;
  return { ok: true, query };
}

export function auditProblemText(problem: ApiProblem): string {
  return problemSentence(problem, {}, { forbidden: m.forbidden });
}
