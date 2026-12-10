<script lang="ts">
// Receivables per customer (CORE-31): credit given in the range, as it stands today in the business zone (`as_of`):
// total, paid, written off, outstanding, the nearest due date and how late it is.
import HandCoinsIcon from "phosphor-svelte/lib/HandCoins";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import type { ReceivableReport, ReceivableReportRow } from "#lib/reports/api.js";
import type { Column } from "#lib/reports/columns.js";
import { count, day } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import EmptyState from "#lib/ui/empty-state.svelte";

const m = messages.reports;
const k = m.receivables;
const c = k.cols;
const load = new ReportLoad<ReceivableReport>();
const retry = followFilter(load, (q) => reportsApi.receivables(q));

const columns: Column<ReceivableReportRow>[] = [
  { key: "customer", label: c.customer, kind: "text", value: (r) => r.name, mobile: "title" },
  { key: "count", label: c.count, kind: "count", value: (r) => r.receivable_count, mobile: "hide" },
  { key: "total", label: c.total, kind: "money", value: (r) => r.total },
  { key: "paid", label: c.paid, kind: "money", value: (r) => r.paid, mobile: "hide" },
  { key: "written_off", label: c.writtenOff, kind: "money", value: (r) => r.written_off, mobile: "hide" },
  { key: "outstanding", label: c.outstanding, kind: "money", value: (r) => r.outstanding },
  { key: "due", label: c.due, kind: "day", value: (r) => r.next_due_date ?? null },
  { key: "overdue", label: c.overdue, kind: "money", value: (r) => r.overdue },
  { key: "days", label: c.days, kind: "count", value: (r) => r.days_overdue },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: ReceivableReport)}
    {#if r.customers.length === 0}
      <EmptyState icon={HandCoinsIcon} title={k.empty} description={k.emptyLead} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: k.outstanding, money: r.totals.outstanding },
          { label: k.overdue, money: r.totals.overdue },
          { label: k.customers, text: count(r.customers.length) },
        ]}
      />
      <p class="text-[13px] text-muted-foreground">{fill(k.asOf, { date: day(r.as_of) })}</p>
      <ReportTable
        label={k.title}
        testid="receivables-table"
        {columns}
        rows={r.customers}
        totals={r.totals}
        key={(row) => row.customer_id}
        initialSort={{ key: "outstanding", dir: "desc" }}
      />
    {/if}
  {/snippet}
</ReportState>
