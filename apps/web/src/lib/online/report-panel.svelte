<script lang="ts">
// Penjualan per kanal: gross, refunds, the commission estimate (the owner's own percent) and the net, per channel.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { dayIn, daysBefore } from "#lib/home/summary.js";
import { businessStore } from "#lib/shell/instance.js";
import Panel from "#lib/ui/panel.svelte";
import { type ChannelReport, OnlineApi, onlineProblemText } from "./api.js";

const m = messages.online.report;
const api = new OnlineApi(makeApiClient(), () => session.businessId);

const today = $derived(dayIn(businessStore.timezone));
let from = $state("");
let to = $state("");
let report = $state<ChannelReport | null>(null);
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
    error = r.problem.status === 400 ? m.badRange : onlineProblemText(r.problem);
    return;
  }
  report = r.data;
}

$effect(() => {
  if (from !== "" && report === null && !busy && error === null) void run();
});
</script>

<Panel title={m.title}>
  <p class="text-[13px] text-foreground-2">{m.lead}</p>
  <form class="flex flex-wrap items-end gap-3" onsubmit={(e) => { e.preventDefault(); void run(); }}>
    <label class="grid gap-1 text-[13px] font-medium">{m.from}<Input type="date" bind:value={from} data-testid="online-report-from" /></label>
    <label class="grid gap-1 text-[13px] font-medium">{m.to}<Input type="date" bind:value={to} data-testid="online-report-to" /></label>
    <Button type="submit" disabled={busy} data-testid="online-report-run">{m.run}</Button>
  </form>
  {#if error}<p class="text-[13px] text-destructive" role="alert">{error}</p>{/if}
  {#if report}
    {#if report.rows.length === 0}
      <p class="rounded-lg border border-dashed border-border px-4 py-6 text-center text-foreground-2" data-testid="online-report-empty">{m.empty}</p>
    {:else}
      <div class="overflow-x-auto rounded-lg border border-border">
        <table class="w-full text-[14px]" data-testid="online-report-table">
          <thead class="text-[12px] text-foreground-2">
            <tr>
              <th class="px-3 py-2 text-start">{m.cols.channel}</th><th class="px-3 py-2 text-end">{m.cols.orders}</th><th class="px-3 py-2 text-end">{m.cols.gross}</th>
              <th class="px-3 py-2 text-end">{m.cols.refunds}</th><th class="px-3 py-2 text-end">{m.cols.commission}</th><th class="px-3 py-2 text-end">{m.cols.net}</th>
            </tr>
          </thead>
          <tbody>
            {#each report.rows as r (r.channel_id)}
              <tr class="border-t border-border-2">
                <td class="px-3 py-2 font-medium">{r.channel_name}</td><td class="num px-3 py-2 text-end">{r.order_count}</td>
                <td class="num px-3 py-2 text-end">{formatIDR(r.gross)}</td><td class="num px-3 py-2 text-end">{formatIDR(r.refunds)}</td>
                <td class="num px-3 py-2 text-end">{formatIDR(r.commission_estimate)}</td><td class="num px-3 py-2 text-end font-semibold">{formatIDR(r.net)}</td>
              </tr>
            {/each}
            <tr class="border-t border-border font-semibold">
              <td class="px-3 py-2">{m.total}</td><td class="num px-3 py-2 text-end">{report.totals.order_count}</td>
              <td class="num px-3 py-2 text-end">{formatIDR(report.totals.gross)}</td><td class="num px-3 py-2 text-end">{formatIDR(report.totals.refunds)}</td>
              <td class="num px-3 py-2 text-end">{formatIDR(report.totals.commission_estimate)}</td><td class="num px-3 py-2 text-end">{formatIDR(report.totals.net)}</td>
            </tr>
          </tbody>
        </table>
      </div>
    {/if}
  {/if}
</Panel>
