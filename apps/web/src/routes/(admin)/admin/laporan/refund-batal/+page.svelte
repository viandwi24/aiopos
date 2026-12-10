<script lang="ts">
// Refunds and voids (PAR-08): every refund and cancelled order or line of the range with who did it and why,
// and the sums per reason and per person. The counts are the cashier report's.
import ArrowCounterClockwiseIcon from "phosphor-svelte/lib/ArrowCounterClockwise";
import { messages } from "#lib";
import type { VoidRefundEntry, VoidRefundReport } from "#lib/reports/api.js";
import type { Column } from "#lib/reports/columns.js";
import { count } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.reports;
const v = m.voidsRefunds;
const c = v.cols;
const load = new ReportLoad<VoidRefundReport>();
const retry = followFilter(load, (q) => reportsApi.refundsVoids(q));

type Reason = VoidRefundReport["by_reason"][number];
type Actor = VoidRefundReport["by_actor"][number];

function kindText(kind: string): string {
  return (v.kinds as Record<string, string>)[kind] ?? kind;
}

function reasonText(code: string): string {
  return (v.reasons as Record<string, string>)[code] ?? code;
}

function itemsText(e: VoidRefundEntry): string {
  return e.items
    .map((i) => `${i.qty} × ${i.variant_name ? `${i.product_name} ${i.variant_name}` : i.product_name}`)
    .join(", ");
}

const entryColumns: Column<VoidRefundEntry>[] = [
  { key: "time", label: c.time, kind: "datetime", value: (e) => e.occurred_at },
  {
    key: "kind",
    label: c.kind,
    kind: "text",
    value: (e) => kindText(e.kind),
    sub: (e) => e.order_number,
    mobile: "title",
  },
  { key: "items", label: c.items, kind: "text", value: itemsText, mobile: "hide", sortable: false },
  { key: "amount", label: c.amount, kind: "money", value: (e) => e.amount },
  {
    key: "reason",
    label: c.reason,
    kind: "text",
    value: (e) => reasonText(e.reason_code),
    sub: (e) => e.reason_note,
    mobile: "hide",
  },
  { key: "actor", label: c.actor, kind: "text", value: (e) => e.actor_name, mobile: "hide" },
  { key: "approver", label: c.approver, kind: "text", value: (e) => e.approver_name, mobile: "hide" },
];

const reasonColumns: Column<Reason>[] = [
  { key: "kind", label: c.kind, kind: "text", value: (r) => kindText(r.kind), mobile: "title" },
  { key: "reason", label: c.reason, kind: "text", value: (r) => reasonText(r.reason_code) },
  { key: "count", label: c.count, kind: "count", value: (r) => r.count },
  { key: "amount", label: c.amount, kind: "money", value: (r) => r.amount },
];

const actorColumns: Column<Actor>[] = [
  { key: "name", label: c.actor, kind: "text", value: (r) => r.name, mobile: "title" },
  { key: "refunds", label: c.refundCount, kind: "count", value: (r) => r.refund_count },
  {
    key: "refund_amount",
    label: c.refundAmount,
    kind: "money",
    value: (r) => r.refund_amount,
    mobile: "hide",
  },
  { key: "voids", label: c.voidCount, kind: "count", value: (r) => r.void_order_count + r.void_line_count },
  { key: "void_amount", label: c.voidAmount, kind: "money", value: (r) => r.void_amount },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: VoidRefundReport)}
    {#if r.entries.length === 0}
      <EmptyState icon={ArrowCounterClockwiseIcon} title={v.empty} description={v.emptyLead} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: v.refunds, text: count(r.totals.refund_count) },
          { label: v.refundAmount, money: r.totals.refund_amount },
          { label: v.voidOrders, text: count(r.totals.void_order_count) },
          { label: v.voidLines, text: count(r.totals.void_line_count) },
          { label: v.voidAmount, money: r.totals.void_amount },
        ]}
      />
      <p class="text-[13px] text-muted-foreground">{v.lead}</p>
      <ReportTable
        label={v.entries}
        testid="voids-table"
        columns={entryColumns}
        rows={r.entries}
        timezone={r.timezone}
        key={(e) => `${e.kind}-${e.id}`}
        initialSort={{ key: "time", dir: "desc" }}
      />
      <div class="grid gap-[14px] lg:grid-cols-2">
        <Panel title={v.byReason}>
          <ReportTable label={v.byReason} testid="voids-reasons" columns={reasonColumns} rows={r.by_reason} key={(x) => `${x.kind}-${x.reason_code}`} />
        </Panel>
        <Panel title={v.byActor}>
          <ReportTable label={v.byActor} testid="voids-actors" columns={actorColumns} rows={r.by_actor} key={(x) => x.member_id ?? x.name} />
        </Panel>
      </div>
    {/if}
  {/snippet}
</ReportState>
