import { formatIDR } from "@pos/ui";
import { messages } from "#lib";
import { problemSentence } from "../api/problem.js";
import type { ApiProblem } from "../catalog/errors.js";
import { fill } from "../catalog/text.js";
import type { BillingModule, BillingNotice, BillingOverview } from "./api.js";

const m = messages.billing;

/** "9 Desember 2026" for an ISO instant, in the business zone. */
export function dayText(iso: string, timeZone = "Asia/Jakarta"): string {
  return new Date(iso).toLocaleDateString("id-ID", {
    day: "numeric",
    month: "long",
    year: "numeric",
    timeZone,
  });
}

/** "Rp1.000 per outlet per bulan", or "Harga belum ditetapkan" when the server has no price (Q8). Never a made-up figure. */
export function planPriceText(price: number | null): string {
  return price === null ? m.plan.priceUnset : fill(m.plan.price, { price: formatIDR(price) });
}

export function modulePriceText(price: number | null): string {
  return price === null ? m.modules.priceUnset : fill(m.modules.price, { price: formatIDR(price) });
}

/** The days a trial has left: "3 hari lagi", "Berakhir hari ini". */
export function daysLeftText(n: number): string {
  return n <= 0 ? m.plan.lastDay : fill(m.plan.daysLeft, { n });
}

export interface UsageRow {
  id: "outlets" | "users" | "devices" | "reports";
  label: string;
  /** "2 dari 2", "12 bulan", or "3 · Tanpa batas". */
  text: string;
  /** 0 to 100 for the bar; null when there is no limit or nothing counted (no bar). */
  percent: number | null;
  over: boolean;
}

function row(id: UsageRow["id"], label: string, used: number, limit: number | null): UsageRow {
  if (limit === null)
    return { id, label, text: `${used} · ${m.usage.unlimited}`, percent: null, over: false };
  return {
    id,
    label,
    text: fill(m.usage.of, { used, limit }),
    percent: Math.min(100, Math.round((used / limit) * 100)),
    over: used > limit,
  };
}

/** Usage against the limits of the plan the business has now; the report history has a limit but no count. */
export function usageRows(o: BillingOverview): UsageRow[] {
  return [
    row("outlets", m.usage.outlets, o.usage.outlets, o.limits.max_outlets),
    row("users", m.usage.users, o.usage.users, o.limits.max_users),
    row("devices", m.usage.devices, o.usage.max_devices_per_outlet, o.limits.max_devices_per_outlet),
    {
      id: "reports",
      label: m.usage.reports,
      text:
        o.limits.report_months === null
          ? m.usage.unlimited
          : fill(m.usage.months, { n: o.limits.report_months }),
      percent: null,
      over: false,
    },
  ];
}

/** One line of the trial banner. */
export function noticeText(n: BillingNotice): string {
  const when = n.days_left <= 0 ? m.banner.today : fill(m.banner.inDays, { n: n.days_left });
  return n.kind === "plan_trial_ending"
    ? fill(m.banner.plan, { when })
    : fill(m.banner.module, { name: n.name, when });
}

/** The line under a module: trial end, paid end, or nothing. */
export function moduleLine(item: BillingModule): string | null {
  if (item.status === "trial" && item.trial_ends_at)
    return fill(m.modules.trialUntil, { date: dayText(item.trial_ends_at) });
  if (item.status === "active" && item.paid_until)
    return fill(m.modules.paidUntil, { date: dayText(item.paid_until) });
  if (item.status === "active") return m.modules.unmetered;
  return null;
}

/** The label of the module payment button for its server-decided action, or null when there is nothing to pay (a trial is started on the Modul page). */
export function moduleActionLabel(item: BillingModule): string | null {
  if (item.action === "checkout") return item.status === "active" ? m.modules.renew : m.modules.activate;
  return null;
}

/** One Indonesian sentence for a refused billing call. */
export function billingProblemText(problem: ApiProblem): string {
  return problemSentence(problem, m.errors, { forbidden: m.errors.forbidden });
}
