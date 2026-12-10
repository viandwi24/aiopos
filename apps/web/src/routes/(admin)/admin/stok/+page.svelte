<script lang="ts">
// Stock levels (A-07, CORE-28): every tracked variant at the chosen outlet with its balance, minimum and state.
// All pages of the outlet are read once, so search, category and "needs attention" answer without a round trip.
// The minimum is edited in the row; "Sesuaikan" opens the adjustment form. Read-only people see neither.
import { SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import PackageIcon from "phosphor-svelte/lib/Package";
import { onMount, untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { businessStore } from "#lib/shell/instance.js";
import { StockAccess } from "#lib/stock/access.svelte.js";
import AdjustSheet from "#lib/stock/adjust-sheet.svelte";
import { StockApi, type StockLevel } from "#lib/stock/api.js";
import {
  emptyFilter,
  filterLevels,
  isFiltered,
  itemName,
  LEVEL_SHOWS,
  type LevelFilter,
  type LevelShow,
  levelState,
  levelStats,
  NO_CATEGORY,
  withMinStock,
} from "#lib/stock/levels.js";
import MinStockCell from "#lib/stock/min-stock-cell.svelte";
import { stockProblemText } from "#lib/stock/movements.js";
import { formatQty } from "#lib/stock/qty.js";
import SectionNav from "#lib/stock/section-nav.svelte";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { replaceState } from "$app/navigation";
import { page } from "$app/state";

const m = messages.stock;
const l = m.levels;
const api = new StockApi(makeApiClient(), () => session.businessId);
const access = new StockAccess();
/** Rows drawn at once; more on request, so a big catalog does not freeze the phone. */
const PAGE = 200;

let outlet = $state<string | null>(null);
let filter = $state<LevelFilter>(emptyFilter());
let levels = $state<StockLevel[]>([]);
let truncated = $state(false);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let categories = $state<{ id: string; name: string }[]>([]);
let shown = $state(PAGE);
let adjustOpen = $state(false);
let adjusting = $state<StockLevel | null>(null);
let run = 0;

const tz = $derived(businessStore.timezone);
const outlets = $derived(businessStore.outlets);
const multiOutlet = $derived(outlets.length > 1);
const rows = $derived(filterLevels(levels, filter));
const stats = $derived(levelStats(levels));
const forbidden = $derived(problem?.status === 403 && problem.code !== "outlet_out_of_scope");
const showOptions = $derived(
  LEVEL_SHOWS.map((value) => ({
    value,
    label: l.filters[value],
    count:
      value === "alerts" ? stats.low + stats.negative : value === "negative" ? stats.negative : undefined,
  })),
);

onMount(() => {
  void api.categories().then((r) => {
    if (r.ok) categories = (r.data.items ?? []).filter((c) => !c.archived);
  });
});

// The outlet comes from the URL once the outlets are known: one outlet is chosen by itself.
$effect(() => {
  if (!businessStore.ready || outlet !== null) return;
  const asked = page.url.searchParams.get("outlet") ?? "";
  const known = businessStore.outlets.some((o) => o.id === asked);
  outlet = known ? asked : businessStore.outlets.length === 1 ? (businessStore.outlets[0]?.id ?? "") : "";
});

$effect(() => {
  if (outlet === null) return;
  const current = outlet;
  untrack(() => load(current));
});

async function load(current: string) {
  const mine = ++run;
  loading = true;
  problem = null;
  shown = PAGE;
  const url = current && multiOutlet ? `/admin/stok?outlet=${current}` : "/admin/stok";
  if (`${page.url.pathname}${page.url.search}` !== url) void replaceState(url, {});
  const result = await api.allLevels(current || null);
  if (mine !== run) return;
  loading = false;
  if (!result.ok) {
    levels = [];
    problem = result.problem;
    return;
  }
  levels = result.data.items;
  truncated = result.data.truncated;
}

function minSaved(variantId: string, minStock: string | null) {
  levels = levels.map((level) => (level.variant_id === variantId ? withMinStock(level, minStock) : level));
}

function openAdjust(level: StockLevel) {
  adjusting = level;
  adjustOpen = true;
}

function adjusted() {
  if (outlet !== null) void load(outlet);
}

function historyHref(level: StockLevel): string {
  const p = new URLSearchParams({ variant: level.variant_id });
  if (multiOutlet) p.set("outlet", level.outlet_id);
  return `/admin/stok/riwayat?${p}`;
}

const tone = { negative: "destructive", low: "warning", ok: "success" } as const;

function qtyClass(level: StockLevel): string {
  const state = levelState(level);
  return state === "negative" ? "text-destructive-text" : state === "low" ? "text-warning-text" : "";
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if access.canWrite}
        <Button href="/admin/stok/opname?mulai=1" variant="outline">{m.counts.start}</Button>
      {/if}
    {/snippet}
  </PageHeader>

  <SectionNav current="levels" />

  {#if forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    <section aria-label={l.search} class="flex flex-wrap items-end gap-3 rounded-xl border border-border bg-card p-3">
      {#if multiOutlet && outlet !== null}
        <label class="grid gap-1 text-[13px] font-medium">
          {m.outlet}
          <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" bind:value={outlet} data-testid="levels-outlet">
            <option value="">{m.allOutlets}</option>
            {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
          </select>
        </label>
      {/if}
      {#if categories.length > 0}
        <label class="grid gap-1 text-[13px] font-medium">
          {l.category}
          <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" bind:value={filter.category} data-testid="levels-category">
            <option value="">{l.allCategories}</option>
            {#each categories as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
            <option value={NO_CATEGORY}>{l.noCategory}</option>
          </select>
        </label>
      {/if}
      <Input
        type="search"
        class="min-w-48 flex-1 bg-muted sm:max-w-xs"
        placeholder={l.search}
        aria-label={l.search}
        autocomplete="off"
        bind:value={filter.search}
        data-testid="levels-search"
      />
      <SegmentedControl
        size="compact"
        label={l.show}
        options={showOptions}
        value={filter.show}
        onchange={(v: LevelShow) => (filter.show = v)}
        testid="levels-show"
      />
      {#if isFiltered(filter)}
        <Button size="sm" variant="ghost" onclick={() => (filter = emptyFilter())}>{l.reset}</Button>
      {/if}
    </section>

    {#if !access.canWrite && !loading && levels.length > 0}
      <p class="text-[13px] text-muted-foreground">{m.readOnly}</p>
    {/if}

    {#if problem && !loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {stockProblemText(problem)}
          <Button size="sm" variant="outline" onclick={() => outlet !== null && load(outlet)}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}

    {#if truncated && !loading}
      <p class="text-[13px] text-warning-text">{fill(l.truncated, { count: levels.length })}</p>
    {/if}

    {#if loading}
      <div class="grid gap-2" role="status" aria-label={l.loading}>
        {#each [0, 1, 2, 3, 4] as n (n)}<Skeleton class="h-11 w-full" />{/each}
      </div>
    {:else if levels.length === 0 && !problem}
      <EmptyState icon={PackageIcon} title={l.empty} description={l.emptyLead} testid="levels-empty">
        {#snippet action()}<Button href="/admin/produk" variant="outline">{l.toProducts}</Button>{/snippet}
      </EmptyState>
    {:else if rows.length === 0 && !problem}
      <EmptyState icon={PackageIcon} title={l.emptyFiltered}>
        {#snippet action()}<Button variant="outline" onclick={() => (filter = emptyFilter())}>{l.reset}</Button>{/snippet}
      </EmptyState>
    {:else if rows.length > 0}
      <!-- Laptop: a table. Phone: one block per row (DESIGN 3.7). -->
      <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{l.table.product}</TableHead>
              {#if multiOutlet && !outlet}<TableHead>{l.table.outlet}</TableHead>{/if}
              <TableHead class="text-end">{l.table.onHand}</TableHead>
              <TableHead class="text-end">{l.table.minStock}</TableHead>
              <TableHead>{l.table.status}</TableHead>
              <TableHead>{l.table.updated}</TableHead>
              <TableHead class="text-end"><span class="sr-only">{l.table.actions}</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each rows.slice(0, shown) as level (`${level.variant_id}:${level.outlet_id}`)}
              {@const st = levelState(level)}
              <TableRow data-testid="level-row" data-state={st}>
                <TableCell>
                  <span class="grid gap-0.5">
                    <span class="text-[14px] font-medium">{itemName(level)}</span>
                    {#if level.sku}<span class="font-mono text-xs text-muted-foreground">{level.sku}</span>{/if}
                  </span>
                </TableCell>
                {#if multiOutlet && !outlet}<TableCell class="text-[13px]">{level.outlet_name}</TableCell>{/if}
                <TableCell numeric class="font-medium {qtyClass(level)}">{formatQty(level.on_hand)}</TableCell>
                <TableCell class="text-end">
                  <MinStockCell {level} {api} canWrite={access.canWrite} onsaved={minSaved} />
                </TableCell>
                <TableCell>
                  {#if st !== "ok"}<Badge variant={tone[st]}>{l.status[st]}</Badge>{:else}<span class="text-[13px] text-muted-foreground">{l.status.ok}</span>{/if}
                </TableCell>
                <TableCell class="num text-[13px] text-foreground-2">{level.updated_at ? dateTimeIn(level.updated_at, tz) : l.never}</TableCell>
                <TableCell class="text-end">
                  <span class="inline-flex gap-1">
                    <Button size="sm" variant="ghost" href={historyHref(level)} aria-label={fill(l.historyOf, { name: itemName(level) })}>{l.history}</Button>
                    {#if access.canWrite}
                      <Button size="sm" variant="outline" onclick={() => openAdjust(level)} aria-label={fill(l.adjustOf, { name: itemName(level) })} data-testid="level-adjust">{l.adjust}</Button>
                    {/if}
                  </span>
                </TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
      <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
        {#each rows.slice(0, shown) as level (`${level.variant_id}:${level.outlet_id}`)}
          {@const st = levelState(level)}
          <li class="grid gap-2 px-3.5 py-3">
            <div class="flex items-start justify-between gap-3">
              <span class="grid min-w-0 gap-0.5">
                <span class="truncate text-[14px] font-medium">{itemName(level)}</span>
                <span class="truncate text-xs text-muted-foreground">
                  {#if level.sku}<span class="font-mono">{level.sku}</span>{/if}{#if multiOutlet && !outlet}{level.sku ? " · " : ""}{level.outlet_name}{/if}
                </span>
              </span>
              <span class="grid justify-items-end gap-1">
                <span class="num text-[15px] font-medium {qtyClass(level)}">{formatQty(level.on_hand)}</span>
                {#if st !== "ok"}<Badge variant={tone[st]}>{l.status[st]}</Badge>{/if}
              </span>
            </div>
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
                {l.table.minStock}
                <MinStockCell {level} {api} canWrite={access.canWrite} onsaved={minSaved} />
              </span>
              <span class="inline-flex gap-1">
                <Button size="sm" variant="ghost" href={historyHref(level)}>{l.history}</Button>
                {#if access.canWrite}
                  <Button size="sm" variant="outline" onclick={() => openAdjust(level)}>{l.adjust}</Button>
                {/if}
              </span>
            </div>
          </li>
        {/each}
      </ul>
      {#if rows.length > shown}
        <Button variant="outline" class="justify-self-center" onclick={() => (shown += PAGE)}>
          {fill(l.showMore, { count: Math.min(PAGE, rows.length - shown) })}
        </Button>
      {/if}
    {/if}
  {/if}
</main>

{#if access.canWrite}
  <AdjustSheet bind:open={adjustOpen} level={adjusting} {api} onsaved={adjusted} />
{/if}
