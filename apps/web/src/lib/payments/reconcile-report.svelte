<script lang="ts">
// "Laporan pencairan": expected (POS) against received (provider) per settlement date (PKG-03).
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import { untrack } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import EmptyState from "../ui/empty-state.svelte";
import type { ProviderInfo, ReconcileApi, ReconFilter, SettlementReport } from "./reconcile-api.js";
import ReconcileExport from "./reconcile-export.svelte";
import ReconcileFilters from "./reconcile-filters.svelte";
import { problemTextOf, statusText } from "./reconcile-rules.js";

let { api, providers }: { api: ReconcileApi; providers: ProviderInfo[] } = $props();

const m = messages.reconcile.report;
let filter = $state<ReconFilter>({ provider: "", status: "", from: "", to: "" });
let report = $state<SettlementReport | null>(null);
let loading = $state(true);
let error = $state<string | null>(null);

let run = 0;
$effect(() => {
  const current = { ...filter };
  untrack(() => void load(current));
});

async function load(f: ReconFilter) {
  const mine = ++run;
  loading = true;
  error = null;
  const r = await api.report(f);
  if (mine !== run) return;
  loading = false;
  if (!r.ok) {
    report = null;
    error = problemTextOf(r.problem);
    return;
  }
  report = r.data;
}
</script>

<section class="grid gap-3">
  <div class="flex flex-wrap items-end justify-between gap-3 rounded-xl border border-border bg-card p-3">
    <ReconcileFilters bind:filter {providers} withStatus={false} />
    <ReconcileExport {api} report="settlement" {filter} disabled={loading || error !== null} />
  </div>
  <p class="text-xs text-muted-foreground">{m.expectedHelp}</p>

  {#if error}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {error}
        <Button size="sm" variant="outline" onclick={() => load({ ...filter })}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if loading && !report}
    <div class="grid gap-2" role="status" aria-label={messages.reconcile.loading}>
      {#each [0, 1, 2] as n (n)}<Skeleton class="h-12 w-full" />{/each}
    </div>
  {:else if report}
    {#if report.days.length === 0}
      <EmptyState icon={CheckCircleIcon} title={m.empty} />
    {:else}
      <div class="overflow-x-auto rounded-xl border border-border bg-card">
        <table class="num w-full min-w-[720px] text-[13px]" data-testid="settlement-table">
          <thead class="text-left text-xs text-muted-foreground">
            <tr>
              <th class="p-2.5 font-medium">{m.colDate}</th>
              <th class="p-2.5 font-medium">{m.colProvider}</th>
              <th class="p-2.5 text-right font-medium">{m.colCount}</th>
              <th class="p-2.5 text-right font-medium">{m.colExpected}</th>
              <th class="p-2.5 text-right font-medium">{m.colGross}</th>
              <th class="p-2.5 text-right font-medium">{m.colFee}</th>
              <th class="p-2.5 text-right font-medium">{m.colNet}</th>
              <th class="p-2.5 text-right font-medium">{m.colDiff}</th>
              <th class="p-2.5 font-medium">{m.colIssues}</th>
            </tr>
          </thead>
          <tbody>
            {#each report.days as d (`${d.settlement_date}/${d.provider_code}`)}
              <tr class="border-t border-border" data-testid="settlement-row">
                <td class="p-2.5">{d.settlement_date}</td>
                <td class="p-2.5">{d.provider_code}</td>
                <td class="p-2.5 text-right">{d.count}</td>
                <td class="p-2.5 text-right">{formatIDR(d.pos_amount)}</td>
                <td class="p-2.5 text-right">{formatIDR(d.gross)}</td>
                <td class="p-2.5 text-right">{formatIDR(d.fee)}</td>
                <td class="p-2.5 text-right font-medium">{formatIDR(d.net)}</td>
                <td class="p-2.5 text-right {d.difference !== 0 ? 'text-destructive-text' : ''}">{formatIDR(d.difference)}</td>
                <td class="p-2.5 text-xs">
                  {d.amount_mismatch + d.missing_in_pos === 0
                    ? m.none
                    : fill(m.issues, { mismatch: String(d.amount_mismatch), missing: String(d.missing_in_pos) })}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
    <section class="grid gap-1.5 rounded-xl border border-border bg-card p-3" aria-label={m.openTitle}>
      <h2 class="text-[14px] font-medium">{m.openTitle}</h2>
      {#if report.open.length === 0}
        <p class="text-[13px] text-muted-foreground">{m.openNone}</p>
      {:else}
        <ul class="grid gap-1 text-[13px]">
          {#each report.open as o (`${o.provider_code}/${o.status}`)}
            <li class="num">
              <span class="font-medium">{o.provider_code}</span> · {statusText(o.status)}: {fill(m.openLine, { count: String(o.count), amount: formatIDR(o.amount) })}
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {/if}
</section>
