<script lang="ts">
// Laba rugi: revenue, cost of goods, expenses over a range. Net sales equals the sales report's.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { messages } from "#lib";
import {
  AccountingApi,
  accountingProblemText,
  monthStart,
  type ProfitLoss,
  rangeOk,
  todayIn,
} from "#lib/accounting/api.js";
import ExportButtons from "#lib/accounting/export-buttons.svelte";
import RangeBar from "#lib/accounting/range-bar.svelte";
import ReportRows from "#lib/accounting/report-rows.svelte";
import SectionNav from "#lib/accounting/section-nav.svelte";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import Amount from "#lib/reports/amount.svelte";
import { businessStore } from "#lib/shell/instance.js";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.accounting;
const t = m.pl;
const api = new AccountingApi(makeApiClient(), () => session.businessId);

const today = todayIn(businessStore.timezone);
let from = $state(monthStart(today));
let to = $state(today);
let report = $state<ProfitLoss | null>(null);
let problem = $state<ApiProblem | null>(null);
let loading = $state(true);
let run = 0;

const valid = $derived(rangeOk(from, to));
const notActive = $derived(problem?.code === "module_not_active");

$effect(() => {
  void [from, to];
  void load();
});

async function load() {
  if (!valid) return;
  const mine = ++run;
  loading = true;
  const r = await api.profitLoss({ from, to });
  if (mine !== run) return;
  loading = false;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  report = r.data;
}
</script>

<svelte:head><title>{m.tabs.profitLoss} · {m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  <SectionNav current="profitLoss" />
  {#if notActive}
    <Alert><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{accountingProblemText(problem)}</AlertDescription></Alert>
  {:else}
    <div class="flex flex-wrap items-end justify-between gap-3">
      <RangeBar bind:from bind:to invalid={!valid} />
      <ExportButtons {api} report="profit-loss" query={{ from, to }} disabled={!valid} />
    </div>
    {#if loading && !report}
      <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
    {:else if report}
      <div class="grid max-w-2xl gap-5" data-testid="profit-loss">
        <ReportRows title={t.revenue} rows={report.revenue} total={report.total_revenue} totalLabel={t.netSales} testid="pl-revenue" />
        <ReportRows title={t.cogs} rows={report.cogs} total={report.total_cogs} totalLabel={t.total} testid="pl-cogs" />
        <div class="flex justify-between border-y border-border py-2 text-[14px] font-semibold" data-testid="pl-gross">
          <span>{t.gross}</span><Amount value={report.gross_profit} class="font-mono" />
        </div>
        <ReportRows title={t.expenses} rows={report.expenses} total={report.total_expenses} totalLabel={t.total} testid="pl-expenses" />
        <div class="flex justify-between rounded-md bg-secondary px-3 py-2.5 text-[15px] font-semibold" data-testid="pl-net">
          <span>{t.net}</span><Amount value={report.net_profit} class="font-mono" />
        </div>
        <p class="text-[12.5px] text-muted-foreground">{m.taxNote}</p>
      </div>
    {/if}
  {/if}
</main>
