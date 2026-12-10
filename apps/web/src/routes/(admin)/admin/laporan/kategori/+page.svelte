<script lang="ts">
// Sales by category (PAR-08): the per-category rows of the per-product report, so the totals are the same.
import SquaresFourIcon from "phosphor-svelte/lib/SquaresFour";
import { messages } from "#lib";
import type { CategorySalesReport, ProductSalesRow } from "#lib/reports/api.js";
import BarChart from "#lib/reports/bar-chart.svelte";
import type { Column } from "#lib/reports/columns.js";
import { topBy } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import ReportTable from "#lib/reports/report-table.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.reports;
const k = m.categoryReport;
const c = k.cols;
const load = new ReportLoad<CategorySalesReport>();
const retry = followFilter(load, (q) => reportsApi.salesByCategory(q));

function name(row: ProductSalesRow): string {
  return row.category_name || k.noCategory;
}

const columns: Column<ProductSalesRow>[] = [
  { key: "category", label: c.category, kind: "text", value: name, mobile: "title" },
  { key: "qty", label: c.qty, kind: "qty", value: (r) => r.qty },
  { key: "refunded_qty", label: c.refundedQty, kind: "qty", value: (r) => r.refunded_qty, mobile: "hide" },
  { key: "gross", label: c.gross, kind: "money", value: (r) => r.gross_sales, mobile: "hide" },
  { key: "discounts", label: c.discounts, kind: "money", value: (r) => r.discounts, mobile: "hide" },
  { key: "refunds", label: c.refunds, kind: "money", value: (r) => r.refunds, mobile: "hide" },
  { key: "net", label: c.net, kind: "money", value: (r) => r.net_sales },
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: CategorySalesReport)}
    {#if r.categories.length === 0}
      <EmptyState icon={SquaresFourIcon} title={k.empty} description={k.emptyLead} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: c.gross, money: r.totals.gross_sales },
          { label: c.discounts, money: r.totals.discounts },
          { label: c.refunds, money: r.totals.refunds },
          { label: c.net, money: r.totals.net_sales },
        ]}
      />
      <p class="text-[13px] text-muted-foreground">{k.lead}</p>
      <Panel title={k.top}>
        <BarChart
          title={k.top}
          testid="categories-chart"
          items={topBy(r.categories, (x) => x.net_sales, 8).map((x) => ({ label: name(x), value: x.net_sales }))}
        />
      </Panel>
      <ReportTable
        label={k.title}
        testid="categories-table"
        {columns}
        rows={r.categories}
        totals={r.totals}
        key={(row) => row.category_id ?? "none"}
        initialSort={{ key: "net", dir: "desc" }}
      />
    {/if}
  {/snippet}
</ReportState>
