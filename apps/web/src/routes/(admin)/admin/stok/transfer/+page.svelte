<script lang="ts">
// Stock transfers between outlets (PKG-01): the list, newest first, and a new draft. Only for a business with two
// outlets or more; one outlet has nothing to transfer, so this screen says so instead of offering buttons.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowsLeftRightIcon from "phosphor-svelte/lib/ArrowsLeftRight";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { session } from "#lib/api/session.svelte.js";
import { businessStore } from "#lib/shell/instance.js";
import { StockAccess } from "#lib/stock/access.svelte.js";
import { StockApi, type StockTransfer } from "#lib/stock/api.js";
import SectionNav from "#lib/stock/section-nav.svelte";
import TransferForm from "#lib/stock/transfer-form.svelte";
import { transferProblemText, transferTone } from "#lib/stock/transfers.js";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { goto } from "$app/navigation";

const m = messages.stock;
const t = m.transfers;
const api = new StockApi(makeApiClient(), () => session.businessId);
const access = new StockAccess();
const list = new CursorList<StockTransfer>((p) => transferProblemText(p, t.errors));

let formOpen = $state(false);

const tz = $derived(businessStore.timezone);
const multiOutlet = $derived(businessStore.outlets.length > 1);
const forbidden = $derived(list.problem?.status === 403 && list.problem.code !== "outlet_out_of_scope");

onMount(load);

function load() {
  void list.refresh((cursor) =>
    api
      .transfers({}, cursor)
      .then((r) => (r.ok ? { ...r, data: { items: r.data.items, next_cursor: r.data.next_cursor } } : r)),
  );
}
</script>

<svelte:head>
  <title>{t.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={t.lead}>
    {#snippet actions()}
      {#if access.canTransfer && multiOutlet && list.items.length > 0}
        <Button onclick={() => (formOpen = true)} data-testid="transfer-create">{t.create}</Button>
      {/if}
    {/snippet}
  </PageHeader>

  <SectionNav current="transfers" />

  {#if forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    {#if !access.canTransfer}
      <Alert><AlertDescription>{t.readOnly}</AlertDescription></Alert>
    {/if}
    {#if list.error && !list.loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {list.error}
          <Button size="sm" variant="outline" onclick={load}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}

    {#if !list.loaded || (list.loading && list.items.length === 0)}
      <div class="grid gap-2" role="status" aria-label={t.loading}>
        {#each [0, 1, 2] as n (n)}<Skeleton class="h-11 w-full" />{/each}
      </div>
    {:else if list.items.length === 0 && !list.error}
      <EmptyState icon={ArrowsLeftRightIcon} title={t.empty} description={t.emptyLead} testid="transfers-empty">
        {#snippet action()}
          {#if access.canTransfer && multiOutlet}<Button onclick={() => (formOpen = true)}>{t.create}</Button>{/if}
        {/snippet}
      </EmptyState>
    {:else if list.items.length > 0}
      <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t.table.number}</TableHead>
              <TableHead>{t.table.from}</TableHead>
              <TableHead>{t.table.to}</TableHead>
              <TableHead class="text-end">{t.table.lines}</TableHead>
              <TableHead>{t.table.status}</TableHead>
              <TableHead>{t.table.created}</TableHead>
              <TableHead class="text-end"><span class="sr-only">{t.view}</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each list.items as tr (tr.id)}
              <TableRow data-testid="transfer-row">
                <TableCell class="num text-[13px]">{tr.number}</TableCell>
                <TableCell class="text-[13px]">{tr.from_outlet_name}</TableCell>
                <TableCell class="text-[13px]">{tr.to_outlet_name}</TableCell>
                <TableCell numeric>{tr.line_count}</TableCell>
                <TableCell><Badge variant={transferTone[tr.status]}>{t.status[tr.status]}</Badge></TableCell>
                <TableCell class="num text-[13px] text-foreground-2">{dateTimeIn(tr.created_at, tz)}</TableCell>
                <TableCell class="text-end"><Button size="sm" variant="ghost" href={`/admin/stok/transfer/${tr.id}`}>{t.view}</Button></TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
      <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
        {#each list.items as tr (tr.id)}
          <li>
            <a href={`/admin/stok/transfer/${tr.id}`} class="flex items-center justify-between gap-3 px-3.5 py-3">
              <span class="grid min-w-0 gap-0.5">
                <span class="num text-[13px] font-medium">{tr.number}</span>
                <span class="truncate text-xs text-muted-foreground">{tr.from_outlet_name} → {tr.to_outlet_name} · {tr.line_count}</span>
              </span>
              <Badge variant={transferTone[tr.status]}>{t.status[tr.status]}</Badge>
            </a>
          </li>
        {/each}
      </ul>
      {#if list.next}
        <Button variant="outline" class="justify-self-center" disabled={list.loading} onclick={() => list.more()}>{messages.common.loadMore}</Button>
      {/if}
    {/if}
  {/if}
</main>

<TransferForm bind:open={formOpen} oncreated={(tr) => goto(`/admin/stok/transfer/${tr.id}`)} />
