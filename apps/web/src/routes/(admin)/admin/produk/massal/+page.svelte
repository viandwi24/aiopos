<script lang="ts">
// Bulk edit of products (PAR-05): export to Excel (the file comes back through "Impor hasil edit"), and a table with
// many-select and one action for the selection. The server applies the action in one transaction and answers per product.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import FileArrowUpIcon from "phosphor-svelte/lib/FileArrowUp";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { CatalogApi } from "#lib/catalog/api.js";
import { CatalogStore } from "#lib/catalog/catalog.svelte.js";
import { problemText } from "#lib/catalog/errors.js";
import { priceLabel } from "#lib/catalog/summary.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import {
  BULK_ACTIONS,
  type BulkAction,
  BulkApi,
  type BulkResult,
  buildPayload,
  bulkCodeText,
  bulkProblemText,
  exportName,
  MAX_BULK,
  resultSummary,
} from "#lib/imports/bulk.js";
import { importProblemText } from "#lib/imports/wizard.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.imports.bulk;
const client = makeApiClient();
const catalogApi = new CatalogApi(client, () => session.businessId);
const api = new BulkApi(client, () => session.businessId);
const store = new CatalogStore(catalogApi);

let ready = $state(false);
let selected = $state<Set<string>>(new Set());
let action = $state<BulkAction | "">("");
let categoryId = $state("");
let mode = $state<"percent" | "amount">("percent");
let value = $state("");
let minStock = $state("");
let includeArchived = $state(false);
let exporting = $state<"xlsx" | "csv" | null>(null);
let busy = $state(false);
let error = $state<string | null>(null);
let result = $state<BulkResult | null>(null);

const count = $derived(selected.size);
const allShown = $derived(store.products.length > 0 && store.products.every((p) => selected.has(p.id)));
const names = $derived(new Map(store.products.map((p) => [p.id, p.name])));

onMount(() => {
  if (session.businessId === null) return;
  ready = true;
  void store.loadCategories();
});

$effect(() => {
  if (!ready) return;
  void [store.query, store.categoryId, store.showArchived];
  const timer = setTimeout(() => void store.refresh(), store.query ? 250 : 0);
  return () => clearTimeout(timer);
});

function toggle(id: string) {
  const next = new Set(selected);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selected = next;
}

function toggleAll() {
  selected = allShown ? new Set() : new Set([...selected, ...store.products.map((p) => p.id)]);
}

async function download(format: "xlsx" | "csv") {
  exporting = format;
  error = null;
  const answer = await api.exportFile(format, includeArchived);
  exporting = null;
  if (!answer.ok) {
    error = `${m.export.failed} ${importProblemText(answer.problem)}`;
    return;
  }
  const url = URL.createObjectURL(answer.data);
  const a = document.createElement("a");
  a.href = url;
  a.download = exportName(format);
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function apply() {
  error = null;
  if (action === "") {
    error = m.errors.chooseAction;
    return;
  }
  if (count > MAX_BULK) {
    error = m.errors.bulk_too_many;
    return;
  }
  const built = buildPayload(action, { categoryId, mode, value, minStock });
  if (!built.ok) {
    error = built.error;
    return;
  }
  busy = true;
  const answer = await api.run([...selected], action, built.payload, uuidv7());
  busy = false;
  if (!answer.ok) {
    error = bulkProblemText(answer.problem);
    return;
  }
  result = answer.data;
  toast.success(resultSummary(answer.data));
  selected = new Set();
  await store.refresh();
}

const failed = $derived(result?.items.filter((i) => i.status === "error") ?? []);
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/produk" class="inline-flex items-center gap-1.5 justify-self-start text-[13px] text-brand-text hover:underline">
    <ArrowLeftIcon class="size-3.5" aria-hidden="true" />{m.back}
  </a>
  <PageHeader title={m.title} lead={m.lead} />

  {#if error}
    <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
  {/if}

  <Panel title={m.export.title} description={m.export.lead}>
    <div class="flex flex-wrap items-center gap-2">
      <Button variant="outline" size="sm" disabled={exporting !== null} onclick={() => download("xlsx")} data-testid="export-xlsx">
        <DownloadSimpleIcon aria-hidden="true" />{exporting === "xlsx" ? m.export.working : m.export.xlsx}
      </Button>
      <Button variant="outline" size="sm" disabled={exporting !== null} onclick={() => download("csv")} data-testid="export-csv">
        <DownloadSimpleIcon aria-hidden="true" />{exporting === "csv" ? m.export.working : m.export.csv}
      </Button>
      <Button size="sm" href="/admin/produk/impor?edit=1" data-testid="import-edit"><FileArrowUpIcon aria-hidden="true" />{m.export.importEdit}</Button>
      <label class="flex items-center gap-2 text-[13px]"><input type="checkbox" bind:checked={includeArchived} />{m.export.includeArchived}</label>
    </div>
  </Panel>

  {#if ready}
    <Panel title={m.select.title}>
      <div class="flex flex-wrap items-center gap-3">
        <Input type="search" class="max-w-xs bg-muted" placeholder={m.select.search} aria-label={m.select.search} autocomplete="off" bind:value={store.query} />
        <select
          class="h-9 rounded-md border border-input bg-card px-3 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring"
          aria-label={m.select.category}
          bind:value={store.categoryId}
        >
          <option value="">{m.select.allCategories}</option>
          {#each store.categories.filter((c) => !c.archived) as category (category.id)}
            <option value={category.id}>{category.name}</option>
          {/each}
        </select>
        <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={store.showArchived} />{m.select.showArchived}</label>
      </div>

      {#if count > 0}
        <div class="grid gap-3 rounded-lg border border-brand-soft-border bg-brand-soft p-3" data-testid="bulk-bar">
          <div class="flex flex-wrap items-center gap-3">
            <p class="text-[14px] font-semibold" role="status">{fill(m.select.selected, { n: count })}</p>
            <Button size="sm" variant="ghost" onclick={() => (selected = new Set())}>{m.select.clear}</Button>
            {#if count > MAX_BULK}<span class="text-xs text-destructive-text">{m.select.tooMany}</span>{/if}
          </div>
          <div class="flex flex-wrap items-end gap-3">
            <Select label={m.action.label} bind:value={action} data-testid="bulk-action">
              <option value="">{m.action.choose}</option>
              {#each BULK_ACTIONS as id (id)}<option value={id}>{m.action[id]}</option>{/each}
            </Select>
            {#if action === "set_category"}
              <Select label={m.action.category} bind:value={categoryId}>
                <option value="">{m.action.noCategoryOption}</option>
                {#each store.categories.filter((c) => !c.archived) as category (category.id)}
                  <option value={category.id}>{category.name}</option>
                {/each}
              </Select>
            {:else if action === "price_adjust"}
              <Select label={m.action.mode} bind:value={mode}>
                <option value="percent">{m.action.percent}</option>
                <option value="amount">{m.action.amount}</option>
              </Select>
              <div class="grid gap-1.5">
                <label for="bulk-value" class="text-[13px] font-medium">{m.action.value}</label>
                <Input id="bulk-value" inputmode="numeric" class="w-32" bind:value />
              </div>
            {:else if action === "set_min_stock"}
              <div class="grid gap-1.5">
                <label for="bulk-min" class="text-[13px] font-medium">{m.action.minStock}</label>
                <Input id="bulk-min" inputmode="decimal" class="w-32" bind:value={minStock} />
              </div>
            {/if}
            <Button disabled={busy || action === "" || count > MAX_BULK} onclick={apply} data-testid="bulk-apply">
              {busy ? m.action.applying : fill(m.action.apply, { n: count })}
            </Button>
          </div>
          {#if action === "price_adjust"}<p class="text-xs text-muted-foreground">{m.action.valueHint}</p>{/if}
          {#if action === "set_min_stock"}<p class="text-xs text-muted-foreground">{m.action.minStockHint}</p>{/if}
        </div>
      {/if}

      {#if result}
        <Alert data-testid="bulk-result" role="status">
          <AlertDescription class="grid gap-1">
            <span class="font-semibold">{m.result.title}: {resultSummary(result)}</span>
            {#if failed.length > 0}
              <span class="text-[13px]">{m.result.failedTitle}</span>
              <ul class="list-disc ps-5 text-[13px]">
                {#each failed as item (item.id)}
                  <li>{names.get(item.id) ?? item.id}: {bulkCodeText(item.code)}</li>
                {/each}
              </ul>
            {/if}
          </AlertDescription>
        </Alert>
      {/if}

      {#if store.error}
        <Alert variant="destructive" role="alert"><AlertDescription>{store.error}</AlertDescription></Alert>
      {:else if store.loaded && store.products.length === 0}
        <p class="text-sm text-muted-foreground">{m.select.empty}</p>
      {:else if store.products.length > 0}
        <div class="overflow-x-auto rounded-lg border border-border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead class="w-10"><input type="checkbox" checked={allShown} onchange={toggleAll} aria-label={m.select.all} data-testid="select-all" /></TableHead>
                <TableHead>{m.select.name}</TableHead>
                <TableHead>{m.select.category}</TableHead>
                <TableHead class="text-end">{m.select.price}</TableHead>
                <TableHead>{m.select.status}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {#each store.products as product (product.id)}
                <TableRow data-testid="bulk-row" class={product.archived ? "opacity-60" : ""}>
                  <TableCell><input type="checkbox" checked={selected.has(product.id)} onchange={() => toggle(product.id)} aria-label={product.name} /></TableCell>
                  <TableCell class="font-medium">{product.name}</TableCell>
                  <TableCell>{store.categoryName(product.category_id) ?? m.select.noCategory}</TableCell>
                  <TableCell numeric>{priceLabel(product)}</TableCell>
                  <TableCell><Badge variant={product.archived ? "secondary" : "success"}>{product.archived ? m.select.archived : m.select.active}</Badge></TableCell>
                </TableRow>
              {/each}
            </TableBody>
          </Table>
        </div>
        {#if store.nextCursor}
          <Button variant="outline" class="justify-self-center" disabled={store.loading} onclick={() => store.more()}>{m.select.loadMore}</Button>
        {/if}
      {/if}
    </Panel>
  {/if}
</main>
