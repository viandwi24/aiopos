<script lang="ts">
// Penjualan per kanal: gross, cancelled, the fee estimate (the owner's own percent) and the net, per shop.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { messages } from "#lib";
import { dayIn, daysBefore } from "../home/summary.js";
import { businessStore } from "../shell/instance.js";
import Panel from "../ui/panel.svelte";
import { type MarketplaceApi, type MarketReport, marketplaceProblemText } from "./api.js";

let { api }: { api: MarketplaceApi } = $props();
const m = messages.marketplace.report;

const today = $derived(dayIn(businessStore.timezone));
let from = $state("");
let to = $state("");
let report = $state<MarketReport | null>(null);
let error = $state<string | null>(null);
let busy = $state(false);

$effect(() => {
  if (businessStore.ready && from === "") {
    to = today;
    from = daysBefore(today, 6);
  }
});

async function run(): Promise<void> {
  if (busy || !/^\d{4}-\d{2}-\d{2}$/.test(from) || !/^\d{4}-\d{2}-\d{2}$/.test(to)) {
    error = m.badRange;
    return;
  }
  busy = true;
  error = null;
  const r = await api.report(from, to);
  busy = false;
  if (!r.ok) {
    error =
      r.problem.status === 400 || r.problem.status === 422 ? m.badRange : marketplaceProblemText(r.problem);
    return;
  }
  report = r.data;
}

$effect(() => {
  if (from !== "" && report === null && !busy && error === null) void run();
});
</script>

<Panel title={m.title} description={m.lead} testid="marketplace-report">
  <form class="flex flex-wrap items-end gap-3" onsubmit={(e) => { e.preventDefault(); void run(); }}>
    <label class="grid gap-1 text-[13px] font-medium">{m.from}<Input type="date" bind:value={from} data-testid="marketplace-report-from" /></label>
    <label class="grid gap-1 text-[13px] font-medium">{m.to}<Input type="date" bind:value={to} data-testid="marketplace-report-to" /></label>
    <Button type="submit" disabled={busy} data-testid="marketplace-report-run">{m.run}</Button>
  </form>
  {#if error}<p class="text-[13px] text-destructive" role="alert">{error}</p>{/if}
  {#if report}
    {#if report.rows.length === 0}
      <p class="rounded-lg border border-dashed border-border px-4 py-6 text-center text-foreground-2" data-testid="marketplace-report-empty">{m.empty}</p>
    {:else}
      <div class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-[14px]" data-testid="marketplace-report-table">
          <thead class="text-[12px] text-foreground-2">
            <tr>
              <th class="px-3 py-2 text-start">{m.cols.shop}</th><th class="px-3 py-2 text-end">{m.cols.orders}</th><th class="px-3 py-2 text-end">{m.cols.gross}</th>
              <th class="px-3 py-2 text-end">{m.cols.cancelled}</th><th class="px-3 py-2 text-end">{m.cols.fee}</th><th class="px-3 py-2 text-end">{m.cols.net}</th>
            </tr>
          </thead>
          <tbody>
            {#each report.rows as r (r.shop_id)}
              <tr class="border-t border-border-2">
                <td class="px-3 py-2 font-medium">{r.shop_name}</td><td class="num px-3 py-2 text-end">{r.order_count}</td>
                <td class="num px-3 py-2 text-end">{formatIDR(r.gross)}</td><td class="num px-3 py-2 text-end">{r.cancelled_count} · {formatIDR(r.cancelled_total)}</td>
                <td class="num px-3 py-2 text-end">{formatIDR(r.fee_estimate)}</td><td class="num px-3 py-2 text-end font-semibold">{formatIDR(r.net)}</td>
              </tr>
            {/each}
            <tr class="border-t border-border font-semibold">
              <td class="px-3 py-2">{m.total}</td><td class="num px-3 py-2 text-end">{report.totals.order_count}</td>
              <td class="num px-3 py-2 text-end">{formatIDR(report.totals.gross)}</td><td class="num px-3 py-2 text-end">{report.totals.cancelled_count} · {formatIDR(report.totals.cancelled_total)}</td>
              <td class="num px-3 py-2 text-end">{formatIDR(report.totals.fee_estimate)}</td><td class="num px-3 py-2 text-end">{formatIDR(report.totals.net)}</td>
            </tr>
          </tbody>
        </table>
      </div>
    {/if}
  {/if}
</Panel>
