<script lang="ts">
// Sales summary (CORE-31): net sales, orders, average and gross profit for the range, the way from gross to net,
// and what was billed. Every figure is the server's; a hidden one (null) is "—" with its reason.
import ChartBarIcon from "phosphor-svelte/lib/ChartBar";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import Amount from "#lib/reports/amount.svelte";
import type { SalesSummary } from "#lib/reports/api.js";
import BarChart from "#lib/reports/bar-chart.svelte";
import { count } from "#lib/reports/format.js";
import ReportState from "#lib/reports/report-state.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import { profitHiddenText } from "#lib/reports/trend.js";
import TrendChart from "#lib/reports/trend-chart.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.reports;
const s = m.summary;
const load = new ReportLoad<SalesSummary>();
let basis = $state<"accrual" | "cash">("accrual");
const retry = followFilter(load, (q) =>
  reportsApi.salesSummary({ ...q, ...(basis === "cash" ? { basis } : {}) }),
);

function pick(next: "accrual" | "cash"): void {
  if (basis === next) return;
  basis = next;
  retry();
}

function isEmpty(r: SalesSummary): boolean {
  return (r.order_count ?? 0) === 0 && (r.refunds ?? 0) === 0;
}
</script>

<div class="flex flex-wrap items-center gap-2 text-[13px]" data-testid="summary-basis">
  <span class="text-muted-foreground">{s.basis.label}</span>
  <div class="inline-flex overflow-hidden rounded-md border border-border-2" role="group" aria-label={s.basis.label}>
    {#each [{ key: "accrual", text: s.basis.accrual }, { key: "cash", text: s.basis.cash }] as o (o.key)}
      <button
        type="button"
        class="px-3 py-1 {basis === o.key ? 'bg-muted font-semibold' : ''}"
        aria-pressed={basis === o.key}
        onclick={() => pick(o.key as "accrual" | "cash")}
      >{o.text}</button>
    {/each}
  </div>
</div>
{#if basis === "cash"}
  <p class="text-[13px] text-muted-foreground" data-testid="summary-basis-note">{s.basis.cashNote}</p>
{/if}

<ReportState {load} {retry}>
  {#snippet children(r: SalesSummary)}
    {#if isEmpty(r)}
      <EmptyState icon={ChartBarIcon} title={s.empty} description={s.emptyLead} testid="report-empty" />
    {:else}
      <StatGrid
        testid="summary-stats"
        items={[
          { label: s.netSales, money: r.net_sales },
          { label: s.orders, text: count(r.order_count) },
          { label: s.average, money: r.average_order },
          { label: s.grossProfit, money: r.gross_profit ?? null, hiddenReason: profitHiddenText(r.gross_profit_hidden_reason) },
        ]}
      />
      {#if (r.net_sales ?? 0) < 0}
        <p class="text-[13px] text-destructive-text" role="status">{s.negativeNote}</p>
      {/if}
      {#if (r.lines_without_cost ?? 0) > 0 && r.gross_profit !== null && r.gross_profit !== undefined}
        <p class="text-[13px] text-muted-foreground">{fill(s.linesWithoutCost, { n: count(r.lines_without_cost) })}</p>
      {/if}

      {#if (r.series?.length ?? 0) > 1}
        <Panel title={s.trend.title} description={s.trend.lead}>
          <TrendChart series={r.series ?? []} testid="summary-trend" />
        </Panel>
      {/if}

      <div class="grid gap-[14px] lg:grid-cols-[3fr_2fr]">
        <Panel title={s.breakdown} description={s.breakdownLead}>
          <BarChart
            title={s.breakdown}
            testid="summary-chart"
            items={[
              { label: s.rows.gross, value: r.gross_sales ?? 0, color: "var(--chart-3)" },
              { label: s.rows.discounts, value: -(r.discounts ?? 0) },
              { label: s.rows.refunds, value: -(r.refunds ?? 0) },
              { label: s.rows.net, value: r.net_sales ?? 0, color: "var(--chart-1)" },
            ]}
          />
        </Panel>
        <Panel title={s.billed} description={s.billedLead}>
          <dl class="grid divide-y divide-border-2 text-[14px]" data-testid="summary-billed">
            {#each [{ label: s.rows.net, value: r.net_sales }, { label: s.rows.tax, value: r.tax }, { label: s.rows.service, value: r.service_charge }] as row (row.label)}
              <div class="flex items-center justify-between gap-3 py-2">
                <dt class="text-foreground-2">{row.label}</dt>
                <dd><Amount value={row.value} /></dd>
              </div>
            {/each}
            <div class="flex items-center justify-between gap-3 py-2 font-semibold">
              <dt>{s.rows.total}</dt>
              <dd><Amount value={r.total_sales} /></dd>
            </div>
            {#if r.basis === "cash"}
              <div class="flex items-center justify-between gap-3 py-2 text-[13px] text-muted-foreground" data-testid="summary-kasbon">
                <dt>{s.basis.kasbonSold}</dt>
                <dd><Amount value={r.kasbon_sold} /></dd>
              </div>
              <div class="flex items-center justify-between gap-3 py-2 text-[13px] text-muted-foreground">
                <dt>{s.basis.kasbonCollected}</dt>
                <dd><Amount value={r.kasbon_collected} /></dd>
              </div>
            {/if}
            <div class="flex items-center justify-between gap-3 py-2 text-[13px] text-muted-foreground">
              <dt>{s.rows.payments}</dt>
              <dd class="num">{count(r.payment_count)}</dd>
            </div>
          </dl>
        </Panel>
      </div>
    {/if}
  {/snippet}
</ReportState>
