<script lang="ts">
// Kasbon (A-09, CORE-20, US-113): open, overdue, due within a week, paid and written off, ordered by due date.
// A row opens the kasbon with its repayments. The chosen tab lives in the URL.
import { formatIDR, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import NotebookIcon from "phosphor-svelte/lib/Notebook";
import { untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { session } from "#lib/api/session.svelte.js";
import { CustomersApi, type Receivable } from "#lib/customers/api.js";
import {
  customerProblemText,
  dayText,
  dueNote,
  RECEIVABLE_TABS,
  type ReceivableTab,
  receivablesQuery,
  receivableTone,
  tabFromUrl,
  tabToUrl,
} from "#lib/customers/rules.js";
import SectionTabs from "#lib/customers/section-tabs.svelte";
import { dayIn } from "#lib/home/summary.js";
import { businessStore } from "#lib/shell/instance.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { replaceState } from "$app/navigation";
import { page } from "$app/state";

const m = messages.customers;
const r = m.receivables;
const api = new CustomersApi(makeApiClient(), () => session.businessId);
const list = new CursorList<Receivable>(customerProblemText);

let tab = $state<ReceivableTab>(tabFromUrl(page.url.searchParams));
let asOf = $state<string | null>(null);

const tz = $derived(businessStore.timezone);
const today = $derived(asOf ?? dayIn(tz));
const forbidden = $derived(list.problem?.status === 403);
const options = RECEIVABLE_TABS.map((value) => ({ value, label: r.filters[value] }));

$effect(() => {
  if (!businessStore.ready) return;
  const current = tab;
  const day = dayIn(tz);
  void session.businessId;
  untrack(() => apply(current, day));
});

function apply(current: ReceivableTab, day: string) {
  const url = `/admin/pelanggan/kasbon${tabToUrl(current)}`;
  if (`${page.url.pathname}${page.url.search}` !== url) void replaceState(url, {});
  const query = receivablesQuery(current, day);
  void list.refresh((cursor) =>
    api.receivables(query, cursor).then((res) => {
      if (!res.ok) return res;
      asOf = res.data.as_of;
      return { ...res, data: { items: res.data.items, next_cursor: res.data.next_cursor } };
    }),
  );
}
</script>

<svelte:head>
  <title>{r.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={r.lead} />

  <SectionTabs current="receivables" />

  <div class="overflow-x-auto">
    <SegmentedControl
      {options}
      value={tab}
      label={r.filters.label}
      size="compact"
      testid="receivable-tab"
      class="w-max"
      onchange={(v) => (tab = v)}
    />
  </div>

  {#if list.error && !list.loading}
    {#if forbidden}
      <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
    {:else}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {list.error}
          <Button size="sm" variant="outline" onclick={() => apply(tab, dayIn(tz))}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
  {/if}

  {#if !list.loaded || (list.loading && list.items.length === 0)}
    <div class="grid gap-2" role="status" aria-label={r.loading}>
      {#each [0, 1, 2, 3, 4] as n (n)}<Skeleton class="h-11 w-full" />{/each}
    </div>
  {:else if list.items.length === 0 && !list.error}
    <EmptyState icon={NotebookIcon} title={r.empty[tab]} description={r.emptyLead} testid="receivables-empty" />
  {:else if list.items.length > 0}
    <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{r.table.customer}</TableHead>
            <TableHead>{r.table.order}</TableHead>
            <TableHead>{r.table.due}</TableHead>
            <TableHead class="text-end">{r.table.amount}</TableHead>
            <TableHead class="text-end">{r.table.paid}</TableHead>
            <TableHead class="text-end">{r.table.outstanding}</TableHead>
            <TableHead>{r.table.status}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each list.items as rec (rec.id)}
            {@const note = dueNote(rec, today)}
            <TableRow data-testid="receivable-row">
              <TableCell>
                <a href={`/admin/pelanggan/kasbon/${rec.id}`} class="font-medium text-brand-text hover:underline">{rec.customer_name}</a>
              </TableCell>
              <TableCell class="font-mono text-[13px]">{rec.order_number}</TableCell>
              <TableCell class="text-[13px]">
                <span class="grid">
                  <span class="num">{dayText(rec.due_date)}</span>
                  {#if note}<span class="text-xs {rec.days_overdue > 0 ? 'text-destructive-text' : 'text-muted-foreground'}">{note}</span>{/if}
                </span>
              </TableCell>
              <TableCell numeric>{formatIDR(rec.amount)}</TableCell>
              <TableCell numeric>{formatIDR(rec.paid)}</TableCell>
              <TableCell numeric>{formatIDR(rec.outstanding)}</TableCell>
              <TableCell>
                <span class="inline-flex flex-wrap gap-1">
                  <Badge variant={receivableTone(rec)}>{r.status[rec.status]}</Badge>
                  {#if rec.over_limit}<Badge variant="warning">{r.overLimit}</Badge>{/if}
                </span>
              </TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    </div>
    <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
      {#each list.items as rec (rec.id)}
        {@const note = dueNote(rec, today)}
        <li>
          <a href={`/admin/pelanggan/kasbon/${rec.id}`} class="flex items-center justify-between gap-3 px-3.5 py-3">
            <span class="grid min-w-0 gap-0.5">
              <span class="truncate text-[14px] font-medium">{rec.customer_name}</span>
              <span class="truncate text-xs text-muted-foreground">{rec.order_number} · {dayText(rec.due_date)}{#if note} · {note}{/if}</span>
            </span>
            <span class="grid justify-items-end gap-1">
              <span class="num text-[14px] font-medium">{formatIDR(rec.status === "open" ? rec.outstanding : rec.amount)}</span>
              <Badge variant={receivableTone(rec)}>{r.status[rec.status]}</Badge>
            </span>
          </a>
        </li>
      {/each}
    </ul>
    {#if list.next}
      <Button variant="outline" class="justify-self-center" disabled={list.loading} onclick={() => list.more()}>{messages.common.loadMore}</Button>
    {/if}
  {/if}
</main>
