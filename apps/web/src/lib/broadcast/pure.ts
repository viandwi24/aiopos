// Pure helpers of the Broadcast screens: reading the filter inputs, the preview sentence, the sample message.
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import type { Campaign, Segment } from "./api.js";

const m = messages.broadcast;

/** A whole number of days 1..3650, or null. */
export function parseDays(text: string): number | null {
  const t = text.trim();
  if (!/^\d{1,4}$/.test(t)) return null;
  const n = Number(t);
  return n >= 1 && n <= 3650 ? n : null;
}

/** A whole rupiah amount above zero ("100.000" and "100000" are the same), or null. */
export function parseSpend(text: string): number | null {
  const t = text.trim().replace(/[.\s]/g, "");
  if (!/^\d{1,13}$/.test(t)) return null;
  const n = Number(t);
  return Number.isSafeInteger(n) && n >= 1 ? n : null;
}

export type VisitFilter = "any" | "within" | "not";

export interface SegmentForm {
  visit: VisitFilter;
  days: string;
  minSpend: string;
  kasbon: boolean;
}

export const emptySegmentForm: SegmentForm = { visit: "any", days: "30", minSpend: "", kasbon: false };

/** The segment the form describes, or the field that is wrong. */
export function segmentOf(
  form: SegmentForm,
): { ok: true; segment: Segment } | { ok: false; field: "days" | "minSpend" } {
  const segment: Segment = {};
  if (form.visit !== "any") {
    const d = parseDays(form.days);
    if (d === null) return { ok: false, field: "days" };
    if (form.visit === "within") segment.visited_within_days = d;
    else segment.not_visited_within_days = d;
  }
  if (form.minSpend.trim() !== "") {
    const s = parseSpend(form.minSpend);
    if (s === null) return { ok: false, field: "minSpend" };
    segment.min_spend = s;
  }
  if (form.kasbon) segment.has_kasbon = true;
  return { ok: true, segment };
}

/** "N pelanggan akan menerima pesan", with how many matched but have not agreed. */
export function previewText(p: { eligible: number; matching: number }): string {
  if (p.eligible === 0) return m.wizard.previewNone;
  const base = fill(m.wizard.preview, { eligible: p.eligible });
  const rest = p.matching - p.eligible;
  return rest > 0 ? `${base}. ${fill(m.wizard.previewMore, { matching: p.matching, rest })}` : base;
}

/** The sample the owner sees: the body with {nama} and {usaha} filled in (the opt-out line is added by the server). */
export function sampleMessage(body: string, businessName: string): string {
  return body.replaceAll("{nama}", "Sari").replaceAll("{usaha}", businessName);
}

/** What a campaign in the list says about its results. */
export function resultText(c: Pick<Campaign, "stats">): string {
  const s = c.stats;
  return fill(m.list.delivered, { sent: s.sent + s.delivered + s.read, failed: s.failed });
}

/** A local date-time input ("2026-12-10T09:00") as an ISO instant, or null when it is not a future time. */
export function futureInstant(local: string, now: Date): string | null {
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(local)) return null;
  const d = new Date(local);
  if (Number.isNaN(d.getTime()) || d.getTime() <= now.getTime()) return null;
  return d.toISOString();
}

/** Segment as a short phrase for the results page. */
export function segmentText(s: Segment | undefined): string {
  if (!s) return m.wizard.filters.visitAny;
  const parts: string[] = [];
  if (s.visited_within_days) parts.push(`${m.wizard.filters.visitWithin}: ${s.visited_within_days}`);
  if (s.not_visited_within_days) parts.push(`${m.wizard.filters.visitNot}: ${s.not_visited_within_days}`);
  if (s.min_spend) parts.push(`${m.wizard.filters.minSpend}: ${s.min_spend}`);
  if (s.has_kasbon) parts.push(m.wizard.filters.kasbon);
  return parts.length > 0 ? parts.join("; ") : m.wizard.filters.visitAny;
}

/**
 * Whether the customer detail may ask for the consent card at all. The consent endpoint answers 409 while the module
 * is off, so the page does not call it then: the module list must be loaded and must list `crm.broadcast` as on.
 */
export function consentCardVisible(
  canConsent: boolean,
  modules: { loaded: boolean; items: readonly { key: string; status: string }[] },
): boolean {
  if (!canConsent || !modules.loaded) return false;
  return modules.items.some((item) => item.key === "crm.broadcast" && item.status !== "disabled");
}
