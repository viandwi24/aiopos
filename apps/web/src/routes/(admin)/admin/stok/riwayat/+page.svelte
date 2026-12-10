<script lang="ts">
// Stock history (kartu stok, CORE-28, US-121): every movement, newest first, with who, when, why and where it came
// from. A link from a level row opens one variant (`?variant=`); the filter lives in the URL.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ClockCounterClockwiseIcon from "phosphor-svelte/lib/ClockCounterClockwise";
import XIcon from "phosphor-svelte/lib/X";
import { onMount, untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { businessStore } from "#lib/shell/instance.js";
import { StockAccess } from "#lib/stock/access.svelte.js";
import AdjustSheet from "#lib/stock/adjust-sheet.svelte";
import { StockApi, type StockLevel, type StockMovement } from "#lib/stock/api.js";
import { itemName } from "#lib/stock/levels.js";
import {
  actorText,
  FILTER_REASONS,
  type HistoryFilter,
  historyFromUrl,
  historyQuery,
  historyToUrl,
  movementSource,
  reasonText,
  reasonTone,
  recordedLate,
  stockProblemText,
} from "#lib/stock/movements.js";
import { formatQty, fromApi } from "#lib/stock/qty.js";
import SectionNav from "#lib/stock/section-nav.svelte";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { replaceState } from "$app/navigation";
import { page } from "$app/state";

const m = messages.stock;
const h = m.history;
const api = new StockApi(makeApiClient(), () => session.businessId);
const access = new StockAccess();
const list = new CursorList<StockMovement>(stockProblemText);

let filter = $state<HistoryFilter>(historyFromUrl(page.url.searchParams));
/** The chosen variant's level at the chosen outlet: its name for the chip, and the target of "Sesuaikan". */
let variantLevel = $state<StockLevel | null>(null);
let adjustOpen = $state(false);

const tz = $derived(businessStore.timezone);
const outlets = $derived(businessStore.outlets);
const multiOutlet = $derived(outlets.length > 1);
const forbidden = $derived(list.problem?.status === 403 && list.problem.code !== "outlet_out_of_scope");
const filtered = $derived(filter.variant !== "" || filter.outlet !== "" || filter.reason !== "");
const variantName = $derived(
  variantLevel ? itemName(variantLevel) : list.items[0] && filter.variant ? itemName(list.items[0]) : "",
);
// Adjusting needs one outlet: the chosen one, or the only one.
const adjustTarget = $derived(variantLevel && (filter.outlet || !multiOutlet) ? variantLevel : null);

onMount(() => {});

$effect(() => {
  const current = { ...filter };
  untrack(() => apply(current));
});

// The level of the chosen variant (for its name and the adjustment form).
$effect(() => {
  const variant = filter.variant;
  const outlet = filter.outlet;
  if (!variant) {
    variantLevel = null;
    return;
  }
  void findLevel(variant, outlet).then((level) => {
    if (filter.variant === variant && filter.outlet === outlet) variantLevel = level;
  });
});

async function findLevel(variant: string, outlet: string): Promise<StockLevel | null> {
  const result = await api.levels({ variant_id: variant, ...(outlet ? { outlet_id: outlet } : {}) }, null);
  if (!result.ok) return null;
  return result.data.items.find((l) => !outlet || l.outlet_id === outlet) ?? null;
}

function apply(current: HistoryFilter) {
  const url = `/admin/stok/riwayat${historyToUrl(current)}`;
  if (`${page.url.pathname}${page.url.search}` !== url) void replaceState(url, {});
  const query = historyQuery(current);
  void list.refresh((cursor) =>
    api
      .movements(query, cursor)
      .then((r) => (r.ok ? { ...r, data: { items: r.data.items, next_cursor: r.data.next_cursor } } : r)),
  );
}

function reset() {
  filter = { outlet: "", variant: "", reason: "" };
}

function qtyClass(movement: StockMovement): string {
  const delta = fromApi(movement.qty_delta) ?? 0;
  return delta < 0 ? "text-destructive-text" : delta > 0 ? "text-success-text" : "";
}

function adjusted() {
  apply({ ...filter });
  const { variant, outlet } = filter;
  void findLevel(variant, outlet).then((level) => {
    if (filter.variant === variant) variantLevel = level;
  });
}
</script>

<svelte:head>
  <title>{h.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={h.lead}>
    {#snippet actions()}
      {#if access.canWrite && adjustTarget}
        <Button onclick={() => (adjustOpen = true)} data-testid="history-adjust">{fill(m.levels.adjustOf, { name: itemName(adjustTarget) })}</Button>
      {/if}
    {/snippet}
  </PageHeader>

  <SectionNav current="history" />

  {#if forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    <section aria-label={h.title} class="flex flex-wrap items-end gap-3 rounded-xl border border-border bg-card p-3">
      {#if multiOutlet}
        <label class="grid gap-1 text-[13px] font-medium">
          {m.outlet}
          <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" bind:value={filter.outlet} data-testid="history-outlet">
            <option value="">{m.allOutlets}</option>
            {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
          </select>
        </label>
      {/if}
      <label class="grid gap-1 text-[13px] font-medium">
        {h.reason}
        <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" bind:value={filter.reason} data-testid="history-reason">
          <option value="">{h.allReasons}</option>
          {#each FILTER_REASONS as r (r)}<option value={r}>{m.reasons[r]}</option>{/each}
        </select>
      </label>
      {#if filter.variant}
        <Badge variant="brand" class="h-8 gap-1 ps-2.5 pe-1" data-testid="history-variant-chip">
          {fill(h.variantChip, { name: variantName || "…" })}
          <button type="button" class="grid size-5 place-items-center rounded hover:bg-brand-soft-border" aria-label={h.clearVariant} onclick={() => (filter.variant = "")}>
            <XIcon class="size-3" aria-hidden="true" />
          </button>
        </Badge>
      {/if}
      {#if filtered}
        <Button size="sm" variant="ghost" onclick={reset}>{h.reset}</Button>
      {/if}
    </section>

    {#if list.error && !list.loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {list.error}
          <Button size="sm" variant="outline" onclick={() => apply({ ...filter })}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}

    {#if !list.loaded || (list.loading && list.items.length === 0)}
      <div class="grid gap-2" role="status" aria-label={h.loading}>
        {#each [0, 1, 2, 3, 4] as n (n)}<Skeleton class="h-11 w-full" />{/each}
      </div>
    {:else if list.items.length === 0 && !list.error}
      <EmptyState icon={ClockCounterClockwiseIcon} title={filtered ? h.emptyFiltered : h.empty} testid="history-empty">
        {#snippet action()}
          {#if filtered}<Button variant="outline" onclick={reset}>{h.reset}</Button>{/if}
        {/snippet}
      </EmptyState>
    {:else if list.items.length > 0}
      <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{h.table.time}</TableHead>
              <TableHead>{h.table.product}</TableHead>
              {#if multiOutlet && !filter.outlet}<TableHead>{h.table.outlet}</TableHead>{/if}
              <TableHead>{h.table.reason}</TableHead>
              <TableHead class="text-end">{h.table.qty}</TableHead>
              <TableHead>{h.table.by}</TableHead>
              <TableHead>{h.table.source}</TableHead>
              <TableHead>{h.table.note}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each list.items as mv (mv.id)}
              {@const source = movementSource(mv)}
              <TableRow data-testid="movement-row">
                <TableCell class="num text-[13px]">
                  <span class="grid gap-0.5">
                    {dateTimeIn(mv.created_at, tz)}
                    {#if recordedLate(mv)}<span class="text-xs text-muted-foreground">{fill(h.recordedLate, { time: dateTimeIn(mv.recorded_at, tz) })}</span>{/if}
                  </span>
                </TableCell>
                <TableCell>
                  <span class="grid gap-0.5">
                    <span class="text-[13px] font-medium">{itemName(mv)}</span>
                    {#if mv.sku}<span class="font-mono text-xs text-muted-foreground">{mv.sku}</span>{/if}
                  </span>
                </TableCell>
                {#if multiOutlet && !filter.outlet}<TableCell class="text-[13px]">{mv.outlet_name}</TableCell>{/if}
                <TableCell><Badge variant={reasonTone(mv.reason)}>{reasonText(mv)}</Badge></TableCell>
                <TableCell numeric class="font-medium {qtyClass(mv)}">{formatQty(mv.qty_delta, { sign: true })}</TableCell>
                <TableCell class="text-[13px]">{actorText(mv)}</TableCell>
                <TableCell class="text-[13px]">
                  {#if source?.href}
                    <a href={source.href} class="font-medium text-brand-text hover:underline">{source.label}</a>
                  {:else if source}
                    {source.label}
                  {:else}–{/if}
                </TableCell>
                <TableCell class="max-w-56 truncate text-[13px] text-foreground-2" title={mv.note ?? undefined}>{mv.note ?? ""}</TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
      <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
        {#each list.items as mv (mv.id)}
          {@const source = movementSource(mv)}
          <li class="grid gap-1 px-3.5 py-3">
            <div class="flex items-start justify-between gap-3">
              <span class="grid min-w-0 gap-0.5">
                <span class="truncate text-[14px] font-medium">{itemName(mv)}</span>
                <span class="truncate text-xs text-muted-foreground">{dateTimeIn(mv.created_at, tz)} · {actorText(mv)}</span>
              </span>
              <span class="num text-[15px] font-medium {qtyClass(mv)}">{formatQty(mv.qty_delta, { sign: true })}</span>
            </div>
            <div class="flex flex-wrap items-center gap-2 text-xs">
              <Badge variant={reasonTone(mv.reason)}>{reasonText(mv)}</Badge>
              {#if source?.href}
                <a href={source.href} class="font-medium text-brand-text hover:underline">{source.label}</a>
              {:else if source}
                <span class="text-muted-foreground">{source.label}</span>
              {/if}
              {#if multiOutlet && !filter.outlet}<span class="text-muted-foreground">{mv.outlet_name}</span>{/if}
            </div>
            {#if mv.note}<p class="text-xs text-foreground-2">{mv.note}</p>{/if}
          </li>
        {/each}
      </ul>
      {#if list.next}
        <Button variant="outline" class="justify-self-center" disabled={list.loading} onclick={() => list.more()}>{messages.common.loadMore}</Button>
      {/if}
    {/if}
  {/if}
</main>

{#if access.canWrite}
  <AdjustSheet bind:open={adjustOpen} level={adjustTarget} {api} onsaved={adjusted} />
{/if}
