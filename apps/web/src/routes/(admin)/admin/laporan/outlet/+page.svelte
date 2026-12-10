<script lang="ts">
// Outlet comparison (PKG-01): every outlet in scope side by side for the chosen range, the server's totals under
// them (the same figures as the combined reports), and a bar per outlet. Only shown with two outlets or more.
import StorefrontIcon from "phosphor-svelte/lib/Storefront";
import { messages } from "#lib";
import type { OutletComparison, OutletComparisonRow } from "#lib/reports/api.js";
import BarChart from "#lib/reports/bar-chart.svelte";
import type { Column } from "#lib/reports/columns.js";
import { percent } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.reports;
const o = m.outlets;
const c = o.cols;
const load = new ReportLoad<OutletComparison>();
const retry = followFilter(load, (q) => reportsApi.outletComparison(q));

const columns: Column<OutletComparisonRow>[] = [
  { key: "outlet", label: c.outlet, kind: "text", value: (r) => r.outlet_name, mobile: "title" },
  { key: "orders", label: c.orders, kind: "count", value: (r) => r.order_count },
  { key: "gross", label: c.gross, kind: "money", value: (r) => r.gross_sales, mobile: "hide" },
  { key: "discounts", label: c.discounts, kind: "money", value: (r) => r.discounts, mobile: "hide" },
  { key: "refunds", label: c.refunds, kind: "money", value: (r) => r.refunds, mobile: "hide" },
  { key: "net", label: c.net, kind: "money", value: (r) => r.net_sales },
  { key: "average", label: c.average, kind: "money", value: (r) => r.average_order, mobile: "hide" },
  {
    key: "profit",
    label: c.profit,
    kind: "money",
    value: (r) => r.gross_profit,
    hiddenReason: o.profitHidden,
    mobile: "hide",
  },
  {
    key: "receivables",
    label: c.receivables,
    kind: "money",
    value: (r) => r.receivables_outstanding,
    mobile: "hide",
  },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: OutletComparison)}
    {#if r.outlets.length < 2}
      <EmptyState icon={StorefrontIcon} title={o.onlyOne} testid="report-empty" />
    {:else if r.totals.order_count === 0 && r.totals.refunds === 0}
      <EmptyState icon={StorefrontIcon} title={o.empty} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: c.net, money: r.totals.net_sales },
          { label: c.orders, text: String(r.totals.order_count) },
          { label: c.average, money: r.totals.average_order },
          { label: c.profit, money: r.totals.gross_profit, hiddenReason: o.profitHidden },
        ]}
      />
      <Panel title={o.share}>
        <BarChart
          title={o.share}
          testid="outlets-chart"
          items={r.outlets
            .filter((x) => x.net_sales > 0)
            .map((x) => ({
              label: x.outlet_name,
              value: x.net_sales,
              note: `${percent(x.net_sales, r.totals.net_sales)} · ${x.order_count}`,
            }))}
        />
      </Panel>
      <ReportTable
        label={o.title}
        testid="outlets-table"
        {columns}
        rows={r.outlets}
        totals={r.totals}
        key={(row) => row.outlet_id ?? "total"}
        initialSort={{ key: "net", dir: "desc" }}
      />
    {/if}
  {/snippet}
</ReportState>
