<script lang="ts">
// Neraca sederhana: assets against liabilities, equity and the profit to date.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { messages } from "#lib";
import { AccountingApi, accountingProblemText, type BalanceSheet, todayIn } from "#lib/accounting/api.js";
import ExportButtons from "#lib/accounting/export-buttons.svelte";
import RangeBar from "#lib/accounting/range-bar.svelte";
import ReportRows from "#lib/accounting/report-rows.svelte";
import SectionNav from "#lib/accounting/section-nav.svelte";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import Amount from "#lib/reports/amount.svelte";
import { businessStore } from "#lib/shell/instance.js";
import { isDay } from "#lib/time.js";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.accounting;
const t = m.bs;
const api = new AccountingApi(makeApiClient(), () => session.businessId);

let from = $state("");
let asOf = $state(todayIn(businessStore.timezone));
let sheet = $state<BalanceSheet | null>(null);
let problem = $state<ApiProblem | null>(null);
let loading = $state(true);
let run = 0;

const notActive = $derived(problem?.code === "module_not_active");

$effect(() => {
  void asOf;
  void load();
});

async function load() {
  if (!isDay(asOf)) return;
  const mine = ++run;
  loading = true;
  const r = await api.balanceSheet(asOf);
  if (mine !== run) return;
  loading = false;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  sheet = r.data;
}
</script>

<svelte:head><title>{m.tabs.balance} · {m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  <SectionNav current="balance" />
  {#if notActive}
    <Alert><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{accountingProblemText(problem)}</AlertDescription></Alert>
  {:else}
    <div class="flex flex-wrap items-end justify-between gap-3">
      <RangeBar bind:from bind:to={asOf} single />
      <ExportButtons {api} report="balance-sheet" query={{ as_of: asOf }} disabled={!isDay(asOf)} />
    </div>
    {#if loading && !sheet}
      <div class="grid gap-2"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
    {:else if sheet}
      <div class="grid gap-6 md:grid-cols-2" data-testid="balance-sheet">
        <ReportRows title={t.assets} rows={sheet.assets} total={sheet.total_assets} totalLabel={t.totalAssets} testid="bs-assets" />
        <div class="grid content-start gap-5">
          <ReportRows title={t.liabilities} rows={sheet.liabilities} total={sheet.total_liabilities} totalLabel={m.pl.total} testid="bs-liabilities" />
          <ReportRows title={t.equity} rows={sheet.equity} total={sheet.total_equity} totalLabel={m.pl.total} testid="bs-equity" />
          <div class="flex justify-between text-[13.5px]"><span>{t.earnings}</span><Amount value={sheet.current_earnings} class="font-mono" /></div>
          <div class="flex items-center justify-between rounded-md bg-secondary px-3 py-2.5 font-semibold">
            <span>{t.totalLiabEquity}</span><Amount value={sheet.total_liabilities_equity} class="font-mono" />
          </div>
          <Badge variant={sheet.balanced ? "success" : "destructive"} data-testid="bs-balanced">{sheet.balanced ? t.balanced : t.unbalanced}</Badge>
        </div>
      </div>
      <p class="text-[12.5px] text-muted-foreground">{t.note}</p>
    {/if}
  {/if}
</main>
