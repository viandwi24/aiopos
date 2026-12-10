<script lang="ts">
// Laba Rugi sederhana (PAR-03): net sales and gross profit are the sales reports' own figures, then the other
// expenses and income from the finance book. Every figure comes from the server; nothing is added up here.
import ReceiptIcon from "phosphor-svelte/lib/Receipt";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import Amount from "#lib/reports/amount.svelte";
import type { ProfitLossReport } from "#lib/reports/api.js";
import ReportState from "#lib/reports/report-state.svelte";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { followFilter, ReportLoad, reportsApi } from "#lib/reports/state.svelte.js";
import Panel from "#lib/ui/panel.svelte";

const m = messages.finance;
const p = m.profitLoss;
const load = new ReportLoad<ProfitLossReport>();
const retry = followFilter(load, (q) => reportsApi.profitLoss(q));
</script>

<ReportState {load} {retry}>
  {#snippet children(r: ProfitLossReport)}
    <StatGrid
      testid="profit-loss-summary"
      items={[
        { label: p.netSales, money: r.net_sales },
        { label: p.grossProfit, money: r.gross_profit, hiddenReason: p.profitHidden },
        { label: p.netProfit, money: r.net_profit, hiddenReason: p.profitHidden },
      ]}
    />
    <Panel title={p.title} description={p.formula} testid="profit-loss-table">
      <dl class="grid text-[14px]">
        {#each [
          { key: "net", label: p.netSales, value: r.net_sales, hidden: false },
          { key: "cogs", label: `− ${p.cogs}`, value: r.cogs, hidden: true },
          { key: "gross", label: p.grossProfit, value: r.gross_profit, hidden: true, strong: true },
          { key: "expenses", label: `− ${p.otherExpenses}`, value: r.other_expenses, hidden: false },
          { key: "income", label: `+ ${p.otherIncome}`, value: r.other_income, hidden: false },
          { key: "profit", label: p.netProfit, value: r.net_profit, hidden: true, strong: true },
        ] as row (row.key)}
          <div
            class="flex items-baseline justify-between gap-3 border-b border-border py-2 last:border-b-0"
            class:font-semibold={row.strong}
            data-testid={`pl-${row.key}`}
          >
            <dt>{row.label}</dt>
            <dd><Amount value={row.value} hiddenReason={p.profitHidden} class="font-mono" /></dd>
          </div>
        {/each}
      </dl>
      {#if r.lines_without_cost > 0 && r.sales_without_cost !== null && r.sales_without_cost !== undefined}
        <p class="text-[13px] text-warning-text" role="status" data-testid="pl-without-cost">
          {p.withoutCost}: <Amount value={r.sales_without_cost} class="font-mono" />.
          {fill(p.withoutCostNote, { lines: String(r.lines_without_cost) })}
        </p>
      {/if}
    </Panel>
    <Panel title={p.breakdown} testid="profit-loss-breakdown">
      {#snippet action()}<a class="underline" href="/admin/keuangan">{p.manage}</a>{/snippet}
      {#if r.expenses.length === 0 && r.income.length === 0}
        <p class="flex items-center gap-2 text-[13px] text-muted-foreground">
          <ReceiptIcon class="size-4" aria-hidden="true" />{p.noEntries}
        </p>
      {:else}
        {#each [{ title: p.expenses, rows: r.expenses, key: "expenses" }, { title: p.income, rows: r.income, key: "income" }] as group (group.key)}
          {#if group.rows.length > 0}
            <div class="grid gap-1" data-testid={`pl-group-${group.key}`}>
              <h3 class="text-[13px] font-medium text-muted-foreground">{group.title}</h3>
              <ul class="grid text-[14px]">
                {#each group.rows as c (c.category_id)}
                  <li class="flex items-baseline justify-between gap-3 border-b border-border py-1.5 last:border-b-0">
                    <span>{c.category_name} <span class="text-[12px] text-muted-foreground">· {c.entry_count} {p.entries.toLowerCase()}</span></span>
                    <Amount value={c.net} class="font-mono" />
                  </li>
                {/each}
              </ul>
            </div>
          {/if}
        {/each}
      {/if}
    </Panel>
  {/snippet}
</ReportState>
