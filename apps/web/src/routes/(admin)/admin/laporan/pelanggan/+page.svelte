<script lang="ts">
// Customer report (PAR-04): what each customer bought in the range, what they got back, when they last came and
// what they still owe. The table sorts in the browser; the export file is the same figures.
import UsersIcon from "phosphor-svelte/lib/Users";
import { messages } from "#lib";
import type { CustomerReport, CustomerReportRow } from "#lib/reports/api.js";
import type { Column } from "#lib/reports/columns.js";
import { count } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import EmptyState from "#lib/ui/empty-state.svelte";

const m = messages.reports;
const k = m.customerReport;
const c = k.cols;
const load = new ReportLoad<CustomerReport>();
const retry = followFilter(load, (q) => reportsApi.customers(q));

const columns: Column<CustomerReportRow>[] = [
  {
    key: "customer",
    label: c.customer,
    kind: "text",
    value: (r) => r.name,
    sub: (r) => r.phone ?? "",
    mobile: "title",
  },
  { key: "orders", label: c.orders, kind: "count", value: (r) => r.order_count, mobile: "hide" },
  { key: "spent", label: c.spent, kind: "money", value: (r) => r.total_spent, mobile: "hide" },
  { key: "refunds", label: c.refunds, kind: "money", value: (r) => r.refunds, mobile: "hide" },
  { key: "net", label: c.net, kind: "money", value: (r) => r.net_spent },
  { key: "average", label: c.average, kind: "money", value: (r) => r.average_order, mobile: "hide" },
  { key: "last", label: c.lastVisit, kind: "datetime", value: (r) => r.last_visit_at ?? null },
  { key: "outstanding", label: c.outstanding, kind: "money", value: (r) => r.outstanding },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: CustomerReport)}
    {#if r.customers.length === 0}
      <EmptyState icon={UsersIcon} title={k.empty} description={k.emptyLead} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: k.customers, text: count(r.customers.length) },
          { label: k.orders, text: count(r.totals.order_count) },
          { label: k.net, money: r.totals.net_spent },
          { label: k.outstanding, money: r.totals.outstanding },
        ]}
      />
      <p class="text-[13px] text-muted-foreground">{k.note}</p>
      <ReportTable
        label={k.title}
        testid="customers-table"
        {columns}
        rows={r.customers}
        totals={r.totals}
        key={(row) => row.customer_id ?? "total"}
        initialSort={{ key: "net", dir: "desc" }}
      />
    {/if}
  {/snippet}
</ReportState>
