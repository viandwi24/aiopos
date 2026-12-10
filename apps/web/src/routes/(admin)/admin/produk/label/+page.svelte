<script lang="ts">
// Labels and barcodes (PAR-15): pick variants, set copies, paper size and what the label shows, then print through the
// browser's print dialog. Each variant can also be downloaded as a PNG, and a variant with no barcode can be given
// an internal EAN-13 (starts with 2) in one tap.
import { barcodeSvg } from "@pos/ui/barcode";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import PrinterIcon from "phosphor-svelte/lib/Printer";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { CatalogApi } from "#lib/catalog/api.js";
import { CatalogStore } from "#lib/catalog/catalog.svelte.js";
import { problemText } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { assignInternalBarcode } from "#lib/labels/internal-barcode.js";
import {
  codeValue,
  entriesOf,
  entryTitle,
  expand,
  type FormatChoice,
  hasOwnBarcode,
  type LabelEntry,
  PAPERS,
  type PaperId,
  pages,
  paperOf,
  parseCopies,
  pngName,
} from "#lib/labels/labels.js";
import { download, svgToPng } from "#lib/labels/png.js";
import { labelCss, labelsHtml, printDocument, printLabels } from "#lib/labels/print-html.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.labels;
const client = makeApiClient();
const api = new CatalogApi(client, () => session.businessId);
const store = new CatalogStore(api);

let ready = $state(false);
let entries = $state<LabelEntry[]>([]);
let paperId = $state<PaperId>("roll58");
let choice = $state<FormatChoice>("auto");
let fields = $state({ name: true, price: true, barcode: true });
let making = $state<string | null>(null);
let error = $state<string | null>(null);

const paper = $derived(paperOf(paperId));
const run = $derived(expand(entries, choice));
const sheets = $derived(pages(run.labels, paper));
const previewHtml = $derived(labelsHtml(run.labels, paper, fields));
const inList = $derived(new Set(entries.map((e) => e.variantId)));

onMount(() => {
  if (session.businessId === null) return;
  ready = true;
  void store.loadCategories();
});

$effect(() => {
  if (!ready) return;
  void [store.query, store.categoryId];
  const timer = setTimeout(() => void store.refresh(), store.query ? 250 : 0);
  return () => clearTimeout(timer);
});

function add(productId: string) {
  const product = store.products.find((p) => p.id === productId);
  if (!product) return;
  const fresh = entriesOf(product).filter((e) => !inList.has(e.variantId));
  entries = [...entries, ...fresh];
}

function remove(variantId: string) {
  entries = entries.filter((e) => e.variantId !== variantId);
}

async function makeInternal(entry: LabelEntry) {
  if (making !== null) return;
  making = entry.variantId;
  error = null;
  const result = await assignInternalBarcode(api, entry.productId, entry.variantId);
  making = null;
  if (!result.ok) {
    error =
      result.problem.code === "barcode_unavailable"
        ? m.errors.barcode_unavailable
        : problemText(result.problem);
    return;
  }
  const saved = result.data.variants.find((v) => v.id === entry.variantId);
  entries = entries.map((e) =>
    e.variantId === entry.variantId ? { ...e, barcode: saved?.barcode ?? null } : e,
  );
  store.put(result.data);
  toast.success(fill(m.list.madeInternal, { code: saved?.barcode ?? "" }));
}

async function png(entry: LabelEntry) {
  const value = codeValue(entry);
  const label = expand([{ ...entry, copies: 1 }], choice).labels[0];
  const drawn = label.problem === null ? barcodeSvg(label.format, value) : null;
  if (!drawn?.ok) return;
  try {
    download(
      await svgToPng(drawn.drawing.svg, drawn.drawing.width, drawn.drawing.height),
      pngName(entry, value),
    );
  } catch {
    toast.error(messages.catalog.errors.unknown);
  }
}

function print() {
  if (run.labels.length === 0) return;
  printLabels(printDocument(run.labels, paper, fields, m.title));
}

function problemOf(entry: LabelEntry): string | null {
  const label = expand([{ ...entry, copies: 1 }], choice).labels[0];
  return label.problem === null ? null : m.problems[label.problem];
}
</script>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      <Button variant="outline" href="/admin/produk"><ArrowLeftIcon aria-hidden="true" />{m.back}</Button>
      <Button onclick={print} disabled={run.labels.length === 0} data-testid="print-labels">
        <PrinterIcon aria-hidden="true" />{m.options.print}
      </Button>
    {/snippet}
  </PageHeader>

  {#if ready}
    <Panel title={m.pick.title}>
      <div class="flex flex-wrap items-center gap-3">
        <Input type="search" class="max-w-xs bg-muted" placeholder={m.pick.search} aria-label={m.pick.search} autocomplete="off" bind:value={store.query} />
        <select
          class="h-9 rounded-md border border-input bg-card px-3 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring"
          aria-label={m.pick.category}
          bind:value={store.categoryId}
        >
          <option value="">{m.pick.allCategories}</option>
          {#each store.categories.filter((c) => !c.archived) as category (category.id)}
            <option value={category.id}>{category.name}</option>
          {/each}
        </select>
      </div>
      {#if store.error}
        <Alert variant="destructive" role="alert"><AlertDescription>{store.error}</AlertDescription></Alert>
      {:else if store.loaded && store.products.length === 0}
        <p class="text-sm text-muted-foreground">{m.pick.empty}</p>
      {:else}
        <ul class="grid gap-1" data-testid="label-products">
          {#each store.products as product (product.id)}
            {@const variants = entriesOf(product)}
            <li class="flex items-center justify-between gap-3 rounded-md border border-border px-3 py-2 text-sm">
              <span class="min-w-0 truncate font-medium">{product.name}{variants.length > 1 ? ` (${variants.length})` : ""}</span>
              <Button
                size="sm"
                variant="outline"
                disabled={variants.length === 0 || variants.every((v) => inList.has(v.variantId))}
                onclick={() => add(product.id)}
              >{variants.every((v) => inList.has(v.variantId)) ? m.pick.added : m.pick.add}</Button>
            </li>
          {/each}
        </ul>
        {#if store.nextCursor !== null}
          <Button variant="outline" size="sm" class="justify-self-start" disabled={store.loading} onclick={() => store.more()}>
            {store.loading ? m.pick.loading : m.pick.loadMore}
          </Button>
        {/if}
      {/if}
    </Panel>

    <Panel title={m.list.title}>
      {#if error}
        <Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>
      {/if}
      {#if entries.length === 0}
        <p class="text-sm text-muted-foreground">{m.list.empty}</p>
      {:else}
        <div class="grid gap-2" data-testid="label-list">
          {#each entries as entry (entry.variantId)}
            {@const problem = problemOf(entry)}
            <div class="grid gap-2 rounded-lg border border-border p-3 sm:grid-cols-[1fr_auto] sm:items-center" data-testid="label-entry">
              <div class="grid min-w-0 gap-1">
                <p class="truncate text-sm font-medium">{entryTitle(entry)}</p>
                {#if hasOwnBarcode(entry)}
                  <p class="font-mono text-xs text-muted-foreground">{entry.barcode}</p>
                {:else}
                  <div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                    <span>{m.list.noBarcode}. {fill(m.list.usesSku, { sku: entry.sku })}</span>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={making !== null}
                      onclick={() => makeInternal(entry)}
                      data-testid="make-internal"
                    >{making === entry.variantId ? m.list.making : m.list.makeInternal}</Button>
                  </div>
                {/if}
                {#if problem}<p class="text-xs text-destructive-text" role="status">{problem}</p>{/if}
              </div>
              <div class="flex items-center gap-2">
                <Input
                  class="w-20"
                  inputmode="numeric"
                  aria-label={fill(m.list.copiesOf, { name: entryTitle(entry) })}
                  value={String(entry.copies)}
                  onchange={(e) => (entry.copies = parseCopies(e.currentTarget.value))}
                />
                <Button size="sm" variant="outline" disabled={problem !== null} onclick={() => png(entry)}>
                  <DownloadSimpleIcon aria-hidden="true" />{m.list.png}
                </Button>
                <Button size="sm" variant="ghost" onclick={() => remove(entry.variantId)}>{m.list.remove}</Button>
              </div>
            </div>
          {/each}
        </div>
        <div class="flex flex-wrap items-center gap-3 text-sm">
          <p role="status" data-testid="label-total">{fill(m.list.total, { n: run.labels.length, p: sheets.length })}</p>
          {#if run.capped}<p class="text-destructive-text">{fill(m.list.capped, { n: run.labels.length })}</p>{/if}
          <Button variant="ghost" size="sm" onclick={() => (entries = [])}>{m.list.clear}</Button>
        </div>
      {/if}
    </Panel>

    <Panel title={m.options.title}>
      <div class="flex flex-wrap items-end gap-3">
        <Select label={m.options.paper} bind:value={paperId}>
          {#each PAPERS as p (p.id)}<option value={p.id}>{m.options.papers[p.id]}</option>{/each}
        </Select>
        <Select label={m.options.format} bind:value={choice}>
          <option value="auto">{m.options.formats.auto}</option>
          <option value="code128">{m.options.formats.code128}</option>
          <option value="ean13">{m.options.formats.ean13}</option>
          <option value="ean8">{m.options.formats.ean8}</option>
          <option value="qr">{m.options.formats.qr}</option>
        </Select>
        <fieldset class="flex items-center gap-4 text-sm">
          <legend class="mb-1 text-[13px] font-medium">{m.options.fields}</legend>
          <label class="flex items-center gap-2"><input type="checkbox" bind:checked={fields.name} />{m.options.name}</label>
          <label class="flex items-center gap-2"><input type="checkbox" bind:checked={fields.price} />{m.options.price}</label>
          <label class="flex items-center gap-2"><input type="checkbox" bind:checked={fields.barcode} />{m.options.barcode}</label>
        </fieldset>
      </div>
      <p class="text-xs text-muted-foreground">{m.options.printHint}</p>
    </Panel>

    <Panel title={m.preview.title}>
      {#if run.labels.length === 0}
        <p class="text-sm text-muted-foreground">{m.preview.empty}</p>
      {:else}
        <!-- The same markup the print frame gets; the classes start with lb- so they stay out of the page's way. -->
        <div class="overflow-auto rounded-lg border border-border bg-muted p-3" data-testid="label-preview">
          {@html `<style>${labelCss(paper)}.lb-page{margin:0 auto 12px;outline:1px solid #ccc}</style>${previewHtml}`}
        </div>
      {/if}
    </Panel>
  {/if}
</main>
