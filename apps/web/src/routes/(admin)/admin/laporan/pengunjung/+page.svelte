<script lang="ts">
// Visitors (PAR-08): paid orders per hour, weekday, day or month in the business zone, with the busiest bucket.
// The totals are the sales summary's order count and billed total.
import { cn } from "@pos/ui";
import UsersThreeIcon from "phosphor-svelte/lib/UsersThree";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import type { VisitorGroup, VisitorReport, VisitorRow } from "#lib/reports/api.js";
import type { Column } from "#lib/reports/columns.js";
import { count } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi, visitorView } from "#lib/reports/state.svelte.js";
import { bucketLabel } from "#lib/reports/visitors.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.reports;
const v = m.visitorReport;
const c = v.cols;
const load = new ReportLoad<VisitorReport>();
const retry = followFilter(load, (q) => reportsApi.visitors(q, visitorView.group));
const groups: VisitorGroup[] = ["hour", "weekday", "day", "month"];

// Another grouping is another read.
$effect(() => {
  void visitorView.group;
  retry();
});

function columns(group: VisitorGroup): Column<VisitorRow>[] {
  return [
    {
      key: "time",
      label: c.time,
      kind: "text",
      value: (r) => bucketLabel(group, r.key),
      mobile: "title",
      sortable: false,
    },
    { key: "orders", label: c.orders, kind: "count", value: (r) => r.order_count },
    { key: "total", label: c.total, kind: "money", value: (r) => r.total_sales },
    { key: "average", label: c.average, kind: "money", value: (r) => r.average_order, mobile: "hide" },
  ];
}

function peakRow(r: VisitorReport): VisitorRow | undefined {
  return r.rows.find((x) => x.key === r.peak);
}

/** Bar heights as shares of the busiest bucket; at least a sliver for a bucket that has visits. */
function share(r: VisitorReport, row: VisitorRow): number {
  const top = peakRow(r)?.order_count ?? 0;
  if (top <= 0 || row.order_count <= 0) return 0;
  return Math.max(row.order_count / top, 0.03);
}
</script>

<ReportState {load} {retry}>
  {#snippet children(r: VisitorReport)}
    <div class="flex gap-1 justify-self-start rounded-lg bg-secondary p-1" role="group" aria-label={v.title}>
      {#each groups as g (g)}
        <button
          type="button"
          class={cn(
            "h-8 rounded-md px-3 text-[13px]",
            visitorView.group === g ? "bg-card font-medium shadow-sm" : "text-muted-foreground hover:text-foreground",
          )}
          aria-pressed={visitorView.group === g}
          onclick={() => (visitorView.group = g)}
          data-testid={`visitors-${g}`}
        >
          {v.groups[g]}
        </button>
      {/each}
    </div>
    {#if r.totals.order_count === 0}
      <EmptyState icon={UsersThreeIcon} title={v.empty} description={v.emptyLead} testid="report-empty" />
    {:else}
      {@const peak = peakRow(r)}
      <StatGrid
        items={[
          { label: v.orders, text: count(r.totals.order_count) },
          { label: v.total, money: r.totals.total_sales },
          { label: v.average, money: r.totals.average_order },
          {
            label: v.peak[r.group],
            text: peak ? bucketLabel(r.group, peak.key) : "—",
          },
        ]}
      />
      {#if peak}
        <p class="text-[13px] text-muted-foreground" data-testid="visitors-peak">
          {v.peak[r.group]}: {bucketLabel(r.group, peak.key)} · {fill(v.peakOrders, { n: count(peak.order_count) })}
        </p>
      {/if}
      {#if r.rows.length <= 31}
        <Panel title={v.groups[r.group]} description={v.lead}>
          <div class="flex h-32 items-end gap-1" role="img" aria-label={v.groups[r.group]} data-testid="visitors-chart">
            {#each r.rows as row (row.key)}
              <div class="flex h-full min-w-0 flex-1 flex-col justify-end" title={`${bucketLabel(r.group, row.key)}: ${row.order_count}`}>
                <div
                  class="w-full rounded-t-sm"
                  style={`height: ${share(r, row) * 100}%; background: ${row.key === r.peak ? "var(--chart-1)" : "var(--chart-3)"}`}
                ></div>
              </div>
            {/each}
          </div>
        </Panel>
      {/if}
      <ReportTable
        label={v.groups[r.group]}
        testid="visitors-table"
        columns={columns(r.group)}
        rows={r.rows}
        totals={{ key: "", order_count: r.totals.order_count, total_sales: r.totals.total_sales, average_order: r.totals.average_order }}
        key={(row) => row.key}
      />
    {/if}
  {/snippet}
</ReportState>
