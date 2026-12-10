<script lang="ts">
// Keuangan sederhana (PAR-03): income and expenses outside a shift. Recording and reversing need finance.manage;
// reading needs report.view. The summary is the profit and loss report's own other-income and other-expense
// figures for the same range and outlet, so this page and the report always agree.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ReceiptIcon from "phosphor-svelte/lib/Receipt";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import {
  type EntryKind,
  FinanceApi,
  type FinanceCategory,
  type FinanceEntry,
  financeProblemText,
  saveBlob,
} from "#lib/finance/api.js";
import RecordSheet from "#lib/finance/record-sheet.svelte";
import VoidDialog from "#lib/finance/void-dialog.svelte";
import { dayIn } from "#lib/home/summary.js";
import Amount from "#lib/reports/amount.svelte";
import type { ProfitLossReport } from "#lib/reports/api.js";
import type { ReportQuery } from "#lib/reports/filters.js";
import { daySpan, MAX_RANGE_DAYS, monthStart } from "#lib/reports/filters.js";
import { day as dayText } from "#lib/reports/format.js";
import StatGrid from "#lib/reports/stat-grid.svelte";
import { reportsApi } from "#lib/reports/state.svelte.js";
import { businessStore } from "#lib/shell/instance.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.finance;
const l = m.list;
const api = new FinanceApi(makeApiClient(), () => session.businessId);

const today = $derived(dayIn(businessStore.timezone));
const outlets = $derived(businessStore.outlets);
const canManage = $derived(session.can("finance.manage"));

let from = $state("");
let to = $state("");
let outlet = $state("");
let kind = $state<EntryKind | "">("");
let entries = $state<FinanceEntry[]>([]);
let cursor = $state<string | null>(null);
let summary = $state<ProfitLossReport | null>(null);
let categories = $state<FinanceCategory[]>([]);
let error = $state<string | null>(null);
let loading = $state(true);
let exportError = $state<string | null>(null);
let exporting = $state<string | null>(null);
let recording = $state(false);
let voiding = $state<FinanceEntry | null>(null);
let run = 0;

// The range starts at the first of the month in the business zone, once the zone is known.
$effect(() => {
  if (!businessStore.ready || from !== "") return;
  from = monthStart(today);
  to = today;
});

const valid = $derived.by(() => {
  const n = daySpan(from, to);
  return from !== "" && to !== "" && Number.isFinite(n) && n >= 1 && n <= MAX_RANGE_DAYS;
});
const query = $derived<ReportQuery & { kind?: EntryKind }>({
  from,
  to,
  ...(outlet ? { outlet_id: outlet } : {}),
  ...(kind ? { kind } : {}),
});

$effect(() => {
  void [from, to, outlet, kind, session.businessId];
  if (valid) void load();
});

async function load() {
  const mine = ++run;
  loading = true;
  const [page, pl] = await Promise.all([
    api.entries({ ...query, limit: 50 }),
    reportsApi.profitLoss({ from, to, ...(outlet ? { outlet_id: outlet } : {}) }),
  ]);
  if (mine !== run) return;
  loading = false;
  if (!page.ok) {
    error = financeProblemText(page.problem);
    entries = [];
    cursor = null;
    summary = null;
    return;
  }
  error = null;
  entries = page.data.items;
  cursor = page.data.next_cursor ?? null;
  summary = pl.ok ? pl.data : null;
}

async function more() {
  if (!cursor || loading) return;
  const mine = run;
  const page = await api.entries({ ...query, limit: 50, cursor });
  if (mine !== run) return;
  if (!page.ok) {
    error = financeProblemText(page.problem);
    return;
  }
  entries = [...entries, ...page.data.items];
  cursor = page.data.next_cursor ?? null;
}

async function loadCategories() {
  const r = await api.categories();
  if (r.ok) categories = r.data.items;
}

$effect(() => {
  void session.businessId;
  void loadCategories();
});

async function download(format: "xlsx" | "csv") {
  if (exporting || !valid) return;
  exporting = format;
  exportError = null;
  const a = await api.export(query, format);
  exporting = null;
  if (!a.ok) {
    exportError = fill(m.export.failed, { reason: financeProblemText(a.problem) });
    return;
  }
  saveBlob(a.data.blob, a.data.filename ?? `keuangan-${from}-${to}.${format}`);
}

/** Entries as the books count them: a reversal is minus. Display only; the totals come from the server. */
const signed = (e: FinanceEntry) => (e.voids_entry_id ? -e.amount : e.amount);
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#each ["xlsx", "csv"] as const as format (format)}
        <Button size="sm" variant="outline" disabled={!valid || exporting !== null} onclick={() => void download(format)} data-testid={`finance-export-${format}`}>
          {m.export[format]}
        </Button>
      {/each}
      <Button size="sm" variant="outline" href="/admin/laporan/laba-rugi">{m.toReport}</Button>
      {#if canManage}
        <Button size="sm" onclick={() => (recording = true)} data-testid="finance-open">{m.record.open}</Button>
      {/if}
    {/snippet}
  </PageHeader>

  {#if !canManage}<p class="text-[13px] text-muted-foreground">{m.readOnly}</p>{/if}
  {#if exportError}<p class="text-[13px] text-destructive-text" role="alert">{exportError}</p>{/if}

  <div class="flex flex-wrap items-end gap-3">
    <Field label={m.range.from} type="date" bind:value={from} data-testid="finance-from" />
    <Field label={m.range.to} type="date" bind:value={to} data-testid="finance-to" />
    <Select label={m.kindFilter} bind:value={kind} data-testid="finance-kind-filter">
      <option value="">{m.kinds.all}</option>
      <option value="income">{m.kinds.income}</option>
      <option value="expense">{m.kinds.expense}</option>
    </Select>
    {#if outlets.length > 1}
      <Select label={m.record.outlet} bind:value={outlet} data-testid="finance-outlet-filter">
        <option value="">{messages.reports.filter.allOutlets}</option>
        {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
      </Select>
    {/if}
    {#if from !== "" && !valid}<p class="text-[13px] text-destructive-text" role="alert">{m.range.invalid}</p>{/if}
  </div>

  {#if summary}
    <StatGrid
      testid="finance-summary"
      items={[
        { label: m.summary.income, money: summary.other_income },
        { label: m.summary.expense, money: summary.other_expenses },
        { label: m.summary.net, money: summary.other_income - summary.other_expenses, note: m.summary.note },
      ]}
    />
  {/if}

  {#if error}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {error}
        <Button size="sm" variant="outline" onclick={() => void load()}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if loading && entries.length === 0}
    <div class="grid gap-2" role="status" aria-label={l.loading}>
      {#each [0, 1, 2, 3] as n (n)}<Skeleton class="h-10 w-full" />{/each}
    </div>
  {:else if entries.length === 0}
    <EmptyState icon={ReceiptIcon} title={l.empty} description={canManage ? l.emptyLead : undefined} testid="finance-empty" />
  {:else}
    <div class="overflow-x-auto rounded-xl border border-border bg-card" data-testid="finance-table">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{l.cols.day}</TableHead>
            <TableHead>{l.cols.kind}</TableHead>
            <TableHead>{l.cols.category}</TableHead>
            <TableHead>{l.cols.outlet}</TableHead>
            <TableHead class="text-right">{l.cols.amount}</TableHead>
            <TableHead>{l.cols.note}</TableHead>
            <TableHead class="w-24"></TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each entries as e (e.id)}
            <TableRow class={e.voided_by_entry_id ? "text-muted-foreground" : undefined} data-testid="finance-row">
              <TableCell class="whitespace-nowrap">{dayText(e.occurred_on)}</TableCell>
              <TableCell>
                <Badge variant={e.kind === "income" ? "success" : "secondary"}>{m.kinds[e.kind]}</Badge>
                {#if e.voids_entry_id}<Badge variant="warning" class="ml-1">{l.reversal}</Badge>{/if}
                {#if e.voided_by_entry_id}<Badge variant="secondary" class="ml-1">{l.voided}</Badge>{/if}
              </TableCell>
              <TableCell>{e.category_name}</TableCell>
              <TableCell>{e.outlet_name || l.wholeBusiness}</TableCell>
              <TableCell class="text-right"><Amount value={signed(e)} class="font-mono" /></TableCell>
              <TableCell class="max-w-64 truncate" title={e.note}>{e.note}{#if e.created_by_name}<span class="block text-[12px] text-muted-foreground">{e.created_by_name}</span>{/if}</TableCell>
              <TableCell class="text-right">
                {#if canManage && !e.voids_entry_id && !e.voided_by_entry_id}
                  <Button size="sm" variant="ghost" aria-label={fill(l.voidLabel, { category: e.category_name, amount: String(e.amount) })} onclick={() => (voiding = e)} data-testid="finance-void">{l.void}</Button>
                {/if}
              </TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    </div>
    {#if cursor}
      <div><Button variant="outline" onclick={() => void more()} data-testid="finance-more">{l.more}</Button></div>
    {/if}
  {/if}
</main>

{#if canManage}
  <RecordSheet bind:open={recording} {api} {categories} {outlets} {today} onsaved={() => void load()} oncategory={() => void loadCategories()} />
  <VoidDialog bind:entry={voiding} {api} ondone={() => void load()} />
{/if}
