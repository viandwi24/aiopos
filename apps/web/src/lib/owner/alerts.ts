// The "Perlu dilihat" list of the owner's phone summary (H-01): tablets that have not sent everything, tablets
// silent for days, shifts closed with a cash variance, kasbon due today or earlier, and shifts flagged for review. Read from existing
// endpoints; a variance the server hides (no `shift.view_expected`) never becomes an alert.
import type { Schemas } from "@pos/contracts";
import { formatIDR } from "@pos/ui";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { varianceView } from "../shifts/summary.js";

type Device = Schemas["Device"];
type ShiftSummary = Schemas["ShiftSummary"];

const a = messages.owner.alerts;

export type AlertTone = "warning" | "destructive" | "info";

export interface OwnerAlert {
  id: string;
  tone: AlertTone;
  text: string;
  href?: string;
}

export interface AlertInput {
  /** `devices_not_synced` of today's sales summary (device codes), when known. */
  notSynced?: readonly string[] | null;
  devices?: readonly Device[] | null;
  shifts?: readonly ShiftSummary[] | null;
  /** `receivables_due` of the owner summary: open kasbon due today or earlier. */
  receivablesDue?: Schemas["OwnerReceivablesDue"] | null;
  /** `open_count` of "Perlu ditinjau": data of tablets the server refused or accepted with a note. */
  syncReviews?: number | null;
  /** Unresolved QRIS payments that never attached to a sale. */
  orphanPayments?: number | null;
}

/** Alerts, most urgent first: a short drawer, then pending sync, then idle tablets, then reviews. */
export function ownerAlerts(input: AlertInput): OwnerAlert[] {
  const out: OwnerAlert[] = [];
  const shifts = input.shifts ?? [];
  const short = shifts.filter((s) => typeof s.variance === "number" && s.variance < 0);
  const over = shifts.filter((s) => typeof s.variance === "number" && s.variance > 0);
  for (const s of [...short, ...over]) {
    const v = varianceView(s.variance);
    out.push({
      id: `variance-${s.id}`,
      tone: v.tone === "destructive" ? "destructive" : "warning",
      text: fill(a.variance, {
        amount: v.amount,
        label: v.label.toLowerCase(),
        device: s.device_code || a.unknownDevice,
        name: s.closed_by?.name ?? s.opened_by.name,
      }),
      href: `/admin/shift/${s.id}`,
    });
  }
  const due = input.receivablesDue;
  if (due && due.count > 0)
    out.push({
      id: "receivables-due",
      tone: "warning",
      text: fill(a.receivablesDue, { n: due.count, amount: formatIDR(due.amount) }),
      href: "/admin/pelanggan/kasbon",
    });
  if (input.orphanPayments && input.orphanPayments > 0)
    out.push({
      id: "orphans",
      tone: "destructive",
      text: fill(a.orphans, { n: input.orphanPayments }),
      href: "/admin/pembayaran",
    });
  if (input.syncReviews && input.syncReviews > 0)
    out.push({
      id: "sync-review",
      tone: "warning",
      text: fill(a.syncReview, { n: input.syncReviews }),
      href: "/admin/sinkron",
    });
  const active = (input.devices ?? []).filter((d) => d.status === "active");
  const pendingCodes = new Set<string>(input.notSynced ?? []);
  for (const d of active) if (d.pending_mutations > 0) pendingCodes.add(d.code);
  if (pendingCodes.size > 0)
    out.push({
      id: "not-synced",
      tone: "warning",
      text: fill(a.notSynced, { n: pendingCodes.size }),
      href: "/admin/perangkat",
    });
  const idle = active.filter((d) => d.idle).length;
  if (idle > 0)
    out.push({ id: "idle", tone: "info", text: fill(a.idle, { n: idle }), href: "/admin/perangkat" });
  for (const s of shifts.filter((x) => x.status === "conflict"))
    out.push({
      id: `conflict-${s.id}`,
      tone: "warning",
      text: fill(a.conflict, { device: s.device_code || a.unknownDevice }),
      href: `/admin/shift/${s.id}`,
    });
  return out;
}

/** "Rp1,2 jt" on the big phone figures when the full amount would not fit (DESIGN 4), full below ten million. */
export function phoneAmount(amount: number): string {
  return amount >= 10_000_000 ? formatIDR(amount, { compact: true }) : formatIDR(amount);
}
