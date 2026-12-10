<script lang="ts">
// Hutang supplier (MOD-07): the summary and aging on top, then the bills, oldest due first. Pay from a row.
import { formatIDR, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import {
  type Bill,
  type BillFilter,
  PurchasingApi,
  purchasingProblemText,
  type Summary,
} from "#lib/purchasing/api.js";
import CreditDialog from "#lib/purchasing/credit-dialog.svelte";
import { billTone } from "#lib/purchasing/format.js";
import PayDialog from "#lib/purchasing/pay-dialog.svelte";
import SectionNav from "#lib/purchasing/section-nav.svelte";
import { businessStore } from "#lib/shell/instance.js";
import { dateIn, dateTimeIn } from "#lib/time.js";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.purchasing;
const t = m.payables;
const PAGE = 50;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);

let items = $state<Bill[]>([]);
let summary = $state<Summary | null>(null);
let filter = $state<BillFilter>("open");
let more = $state(false);
let loading = $state(true);
let loaded = $state(false);
let problem = $state<ApiProblem | null>(null);
let payOpen = $state(false);
let paying = $state<Bill | null>(null);
let creditOpen = $state(false);
let expanded = $state<string | null>(null);
let run = 0;

const tz = $derived(businessStore.timezone);
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const options = (["open", "overdue", "paid", "all"] as const).map((v) => ({ value: v, label: t.filters[v] }));
const aging = $derived(
  summary
    ? [
        { label: t.aging.current, value: summary.aging.current },
        { label: t.aging.d1, value: summary.aging.days_1_30 },
        { label: t.aging.d31, value: summary.aging.days_31_60 },
        { label: t.aging.d61, value: summary.aging.days_61_90 },
        { label: t.aging.d90, value: summary.aging.over_90 },
      ]
    : [],
);

onMount(() => void refresh());

async function refresh() {
  void api.summary().then((r) => {
    if (r.ok) summary = r.data;
  });
  await load(false);
}

async function load(append: boolean) {
  const mine = ++run;
  loading = true;
  const r = await api.bills({ status: filter, offset: append ? items.length : 0, limit: PAGE });
  if (mine !== run) return;
  loading = false;
  loaded = true;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  items = append ? [...items, ...r.data.items] : r.data.items;
  more = r.data.items.length === PAGE;
}

function pay(b: Bill) {
  paying = b;
  payOpen = true;
}

async function toggle(b: Bill) {
  if (expanded === b.id) {
    expanded = null;
    return;
  }
  const r = await api.bill(b.id);
  if (r.ok) items = items.map((x) => (x.id === b.id ? r.data : x));
  expanded = b.id;
}
</script>

<svelte:head><title>{t.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  <SectionNav current="payables" />

  {#if notActive}
    <Alert><AlertDescription class="flex flex-wrap items-center justify-between gap-3">{m.notActive}<Button size="sm" variant="outline" href="/admin/modul">{m.toModules}</Button></AlertDescription></Alert>
  {:else if forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    {#if summary}
      <div class="grid gap-3 sm:grid-cols-3" data-testid="payables-summary">
        <div class="rounded-xl border border-border bg-card p-4">
          <p class="text-[13px] text-muted-foreground">{t.summary.outstanding}</p>
          <p class="num text-[22px] font-medium">{formatIDR(summary.outstanding)}</p>
          <p class="text-xs text-muted-foreground">{fill(t.summary.count, { count: String(summary.open_count) })}</p>
        </div>
        <div class="rounded-xl border border-border bg-card p-4">
          <p class="text-[13px] text-muted-foreground">{t.summary.overdue}</p>
          <p class="num text-[22px] font-medium {summary.overdue > 0 ? 'text-destructive-text' : ''}">{formatIDR(summary.overdue)}</p>
          <p class="text-xs text-muted-foreground">{fill(t.summary.count, { count: String(summary.overdue_count) })}</p>
        </div>
        <div class="rounded-xl border border-border bg-card p-4">
          <p class="text-[13px] text-muted-foreground">{t.summary.dueSoon}</p>
          <p class="num text-[22px] font-medium">{formatIDR(summary.due_soon)}</p>
          <p class="text-xs text-muted-foreground">{fill(t.summary.count, { count: String(summary.due_soon_count) })}</p>
        </div>
      </div>
      <section class="grid gap-2" aria-label={t.aging.title}>
        <h2 class="text-[13px] font-medium">{t.aging.title}</h2>
        <dl class="grid grid-cols-2 gap-2 sm:grid-cols-5" data-testid="payables-aging">
          {#each aging as a (a.label)}
            <div class="rounded-lg border border-border bg-card px-3 py-2"><dt class="text-xs text-muted-foreground">{a.label}</dt><dd class="num text-[14px]">{formatIDR(a.value)}</dd></div>
          {/each}
        </dl>
      </section>
    {/if}

    {#if problem && !loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {purchasingProblemText(problem)}
          <Button size="sm" variant="outline" onclick={refresh}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
    <SegmentedControl size="compact" label={t.title} {options} value={filter} onchange={(v: BillFilter) => { filter = v; void load(false); }} testid="bill-filter" />

    {#if !loaded || (loading && items.length === 0)}
      <div class="grid gap-2" role="status" aria-label={t.loading}>{#each [0, 1, 2] as n (n)}<Skeleton class="h-11 w-full" />{/each}</div>
    {:else if items.length === 0 && !problem}
      <p class="text-[14px] text-muted-foreground" data-testid="bills-empty">{filter === "open" ? `${t.empty}. ${t.emptyLead}` : t.emptyFiltered}</p>
    {:else if items.length > 0}
      <div class="overflow-x-auto rounded-xl border border-border bg-card">
        <Table data-testid="bill-table">
          <TableHeader>
            <TableRow>
              <TableHead>{t.table.number}</TableHead>
              <TableHead>{t.table.supplier}</TableHead>
              <TableHead>{t.table.due}</TableHead>
              <TableHead class="text-end">{t.table.amount}</TableHead>
              <TableHead class="text-end">{t.table.balance}</TableHead>
              <TableHead>{t.table.status}</TableHead>
              <TableHead class="text-end"><span class="sr-only">{t.table.actions}</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each items as b (b.id)}
              <TableRow data-testid="bill-row">
                <TableCell class="num text-[13px]">{b.number}</TableCell>
                <TableCell class="text-[13px]">{b.supplier_name}</TableCell>
                <TableCell class="num text-[13px]">{dateIn(`${b.due_date}T12:00:00Z`, "UTC")}{b.days_overdue > 0 ? ` · ${fill(t.late, { days: String(b.days_overdue) })}` : ""}</TableCell>
                <TableCell numeric>{formatIDR(b.amount)}</TableCell>
                <TableCell numeric>{formatIDR(b.balance)}</TableCell>
                <TableCell><Badge variant={billTone[b.status]}>{m.billStatus[b.status]}</Badge></TableCell>
                <TableCell class="text-end whitespace-nowrap">
                  <Button size="sm" variant="ghost" onclick={() => toggle(b)}>{t.history}</Button>
                  {#if b.balance > 0}<Button size="sm" variant="ghost" onclick={() => { paying = b; creditOpen = true; }} data-testid="bill-credit">{m.creditUse.open}</Button>{/if}
                  {#if b.balance > 0}<Button size="sm" onclick={() => pay(b)} data-testid="bill-pay">{t.pay}</Button>{/if}
                </TableCell>
              </TableRow>
              {#if expanded === b.id}
                <TableRow>
                  <TableCell colspan={7} class="bg-muted/40 text-[13px]">
                    {#if (b.payments ?? []).length === 0}
                      {t.noPayments}
                    {:else}
                      <ul class="grid gap-1">
                        {#each b.payments ?? [] as p (p.id)}
                          <li class="num">{dateTimeIn(p.paid_at, tz)} · {formatIDR(p.amount)} · {m.methods[p.method]}{p.note ? ` · ${p.note}` : ""}</li>
                        {/each}
                      </ul>
                    {/if}
                  </TableCell>
                </TableRow>
              {/if}
            {/each}
          </TableBody>
        </Table>
      </div>
      {#if more}<Button variant="outline" class="justify-self-center" disabled={loading} onclick={() => load(true)}>{t.more}</Button>{/if}
    {/if}
  {/if}
</main>

<PayDialog bind:open={payOpen} bill={paying} {api} onsaved={() => refresh()} />
<CreditDialog bind:open={creditOpen} bill={paying} {api} onsaved={() => refresh()} />
