<script lang="ts">
// Sales by product (CORE-31): per variant or per category, the best sellers as bars, and a sortable table with
// the server's totals. Gross profit is "—" without `report.view_profit` or without cost prices.
import { cn } from "@pos/ui";
import PackageIcon from "phosphor-svelte/lib/Package";
import { messages } from "#lib";
import type { ProductSalesReport, ProductSalesRow } from "#lib/reports/api.js";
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
const p = m.products;
const c = p.cols;
const load = new ReportLoad<ProductSalesReport>();
const retry = followFilter(load, (q) => reportsApi.salesByProduct(q));

let by = $state<"variant" | "category">("variant");

function productName(row: ProductSalesRow): string {
  const name = row.product_name ?? "";
  return row.variant_name && row.variant_name !== name ? `${name} · ${row.variant_name}` : name;
}

function categoryName(row: ProductSalesRow): string {
  return row.category_name || p.noCategory;
}

const figures: Column<ProductSalesRow>[] = [
  { key: "qty", label: c.qty, kind: "qty", value: (r) => r.qty },
  { key: "refunded_qty", label: c.refundedQty, kind: "qty", value: (r) => r.refunded_qty, mobile: "hide" },
  { key: "gross", label: c.gross, kind: "money", value: (r) => r.gross_sales },
  { key: "discounts", label: c.discounts, kind: "money", value: (r) => r.discounts, mobile: "hide" },
  { key: "refunds", label: c.refunds, kind: "money", value: (r) => r.refunds, mobile: "hide" },
  { key: "net", label: c.net, kind: "money", value: (r) => r.net_sales },
  {
    key: "profit",
    label: c.profit,
    kind: "money",
    value: (r) => r.gross_profit,
    hiddenReason: m.hiddenProfit,
  },
];

const variantColumns: Column<ProductSalesRow>[] = [
  {
    key: "product",
    label: c.product,
    kind: "text",
    value: productName,
    sub: (r) => r.sku ?? "",
    mobile: "title",
  },
  { key: "category", label: c.category, kind: "text", value: categoryName, mobile: "hide" },
  ...figures,
];

const categoryColumns: Column<ProductSalesRow>[] = [
  { key: "category", label: c.category, kind: "text", value: categoryName, mobile: "title" },
  ...figures,
];
</script>

<ReportState {load} {retry}>
  {#snippet children(r: ProductSalesReport)}
    {#if r.variants.length === 0}
      <EmptyState icon={PackageIcon} title={p.empty} testid="report-empty" />
    {:else}
      <StatGrid
        items={[
          { label: c.gross, money: r.totals.gross_sales },
          { label: c.discounts, money: r.totals.discounts },
          { label: c.refunds, money: r.totals.refunds },
          { label: c.net, money: r.totals.net_sales },
          { label: c.profit, money: r.totals.gross_profit, hiddenReason: m.hiddenProfit },
        ]}
      />
      <Panel title={p.top}>
        <BarChart
          title={p.top}
          testid="products-chart"
          items={topBy(r.variants, (v) => v.net_sales, 8).map((v) => ({
            label: productName(v),
            value: v.net_sales,
            note: categoryName(v),
          }))}
        />
      </Panel>
      <div class="flex gap-1 justify-self-start rounded-lg bg-secondary p-1" role="group" aria-label={p.title}>
        {#each [["variant", p.byVariant], ["category", p.byCategory]] as const as [value, label] (value)}
          <button
            type="button"
            class={cn(
              "h-8 rounded-md px-3 text-[13px]",
              by === value ? "bg-card font-medium shadow-sm" : "text-muted-foreground hover:text-foreground",
            )}
            aria-pressed={by === value}
            onclick={() => (by = value)}
          >
            {label}
          </button>
        {/each}
      </div>
      {#if by === "variant"}
        <ReportTable
          label={p.byVariant}
          testid="products-table"
          columns={variantColumns}
          rows={r.variants}
          totals={r.totals}
          key={(row) => row.variant_id ?? productName(row)}
          initialSort={{ key: "net", dir: "desc" }}
        />
      {:else}
        <ReportTable
          label={p.byCategory}
          testid="categories-table"
          columns={categoryColumns}
          rows={r.categories}
          totals={r.totals}
          key={(row) => row.category_id ?? "none"}
          initialSort={{ key: "net", dir: "desc" }}
        />
      {/if}
    {/if}
  {/snippet}
</ReportState>
