<script lang="ts">
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@pos/ui/ui/dialog";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import FileArrowUpIcon from "phosphor-svelte/lib/FileArrowUp";
import ListChecksIcon from "phosphor-svelte/lib/ListChecks";
import PackageIcon from "phosphor-svelte/lib/Package";
import PlusIcon from "phosphor-svelte/lib/Plus";
import TagIcon from "phosphor-svelte/lib/Tag";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { CatalogApi } from "#lib/catalog/api.js";
import { CatalogStore } from "#lib/catalog/catalog.svelte.js";
import CategorySheet from "#lib/catalog/category-sheet.svelte";
import { problemText } from "#lib/catalog/errors.js";
import OutletPricesDialog from "#lib/catalog/outlet-prices-dialog.svelte";
import ProductSheet from "#lib/catalog/product-sheet.svelte";
import {
  costLabel,
  defaultVariant,
  hasRealVariants,
  type Product,
  priceLabel,
} from "#lib/catalog/summary.js";
import { fill } from "#lib/catalog/text.js";
import { FilesApi } from "#lib/files/api.js";
import FileImage from "#lib/files/file-image.svelte";
import { ModifiersApi } from "#lib/modifiers/api.js";
import ProductGroupsDialog from "#lib/modifiers/product-groups-dialog.svelte";
import { businessStore } from "#lib/shell/instance.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.catalog;
const api = new CatalogApi(makeApiClient(), () => session.businessId);
const store = new CatalogStore(api);
const filesApi = new FilesApi(makeApiClient(), () => session.businessId);
const modifiersApi = new ModifiersApi(makeApiClient(), () => session.businessId);
const mm = messages.modifiers;

let groupsOpen = $state(false);
let groupsOf = $state<Product | null>(null);

function openGroups(product: Product) {
  groupsOf = product;
  groupsOpen = true;
}

let pricesOpen = $state(false);
let pricesOf = $state<Product | null>(null);
// A business with one outlet has nothing to price per outlet: no button, no dialog (PKG-01).
const multiOutlet = $derived(businessStore.outlets.length > 1);

function openPrices(product: Product) {
  pricesOf = product;
  pricesOpen = true;
}

let sheetOpen = $state(false);
let editing = $state<Product | null>(null);
let categoriesOpen = $state(false);
let archiving = $state<Product | null>(null);
let archiveOpen = $state(false);
let archiveError = $state<string | null>(null);
let working = $state(false);
let ready = $state(false);

onMount(() => {
  if (session.businessId === null) return;
  ready = true;
  void store.loadCategories();
});

// Search waits a moment after the last key; the other filters apply at once.
$effect(() => {
  if (!ready) return;
  const key = [store.query, store.categoryId, store.showArchived];
  void key;
  const timer = setTimeout(() => void store.refresh(), store.query ? 250 : 0);
  return () => clearTimeout(timer);
});

function create() {
  editing = null;
  sheetOpen = true;
}

function edit(product: Product) {
  editing = product;
  sheetOpen = true;
}

function askArchive(product: Product) {
  archiving = product;
  archiveError = null;
  archiveOpen = true;
}

async function setArchived(product: Product, archived: boolean) {
  working = true;
  const result = await api.updateProduct(product.id, { archived }, null);
  working = false;
  if (!result.ok) {
    if (archived) archiveError = problemText(result.problem);
    else toast.error(problemText(result.problem, "restore"));
    return;
  }
  store.put(result.data);
  archiveOpen = false;
  toast.success(archived ? m.archived : m.restored);
}

// Category, variant count and kind in one quiet line under the name.
function meta(product: Product): string {
  return [
    store.categoryName(product.category_id) ?? m.noCategory,
    hasRealVariants(product) ? fill(m.table.variants, { n: product.variants.length }) : null,
    product.kind === "service" ? m.table.service : null,
  ]
    .filter((part) => part !== null)
    .join(" · ");
}

function skuOf(product: Product): string {
  return defaultVariant(product)?.sku ?? "";
}
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      <Button variant="outline" onclick={() => (categoriesOpen = true)} disabled={!ready}><TagIcon aria-hidden="true" />{m.categories}</Button>
      <Button variant="outline" href="/admin/produk/opsi"><ListChecksIcon aria-hidden="true" />{mm.title}</Button>
      <Button variant="outline" href="/admin/produk/impor" data-testid="open-import"><FileArrowUpIcon aria-hidden="true" />{messages.imports.open}</Button>
      <Button variant="outline" href="/admin/produk/massal" data-testid="open-bulk">{messages.imports.bulk.open}</Button>
      <Button variant="outline" href="/admin/produk/label" data-testid="open-labels">{messages.labels.open}</Button>
      <Button onclick={create} disabled={!ready}><PlusIcon aria-hidden="true" />{m.newProduct}</Button>
    {/snippet}
  </PageHeader>

  {#if !ready}
    <Alert><AlertDescription>{m.session.noBusiness}</AlertDescription></Alert>
  {:else}
    <div class="flex flex-wrap items-center gap-3 rounded-xl border border-border bg-card p-2.5">
      <Input type="search" class="max-w-xs bg-muted" placeholder={m.search} aria-label={m.search} autocomplete="off" bind:value={store.query} />
      <select
        class="h-9 rounded-md border border-input bg-card px-3 text-sm text-foreground outline-none focus-visible:border-ring focus-visible:shadow-ring"
        aria-label={m.form.category}
        bind:value={store.categoryId}
      >
        <option value="">{m.allCategories}</option>
        {#each store.categories.filter((c) => !c.archived) as category (category.id)}
          <option value={category.id}>{category.name}</option>
        {/each}
      </select>
      <label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={store.showArchived} />{m.showArchived}</label>
    </div>

    {#if store.error}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex items-center justify-between gap-3">
          {store.error}
          <Button size="sm" variant="outline" onclick={() => store.refresh()}>{m.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}

    {#if !store.loaded && store.loading}
      <div class="grid gap-2" role="status" aria-label={m.loading}>
        {#each [0, 1, 2, 3] as n (n)}<Skeleton class="h-12 w-full" />{/each}
      </div>
    {:else if store.loaded && store.products.length === 0 && !store.error}
      <EmptyState icon={PackageIcon} title={store.filtered ? m.emptyFiltered : m.empty}>
        {#snippet action()}
          {#if !store.filtered}<Button variant="outline" onclick={create}><PlusIcon aria-hidden="true" />{m.newProduct}</Button>{/if}
        {/snippet}
      </EmptyState>
    {:else if store.products.length > 0}
      <div class="overflow-x-auto rounded-xl border border-border bg-card">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{m.table.name}</TableHead>
              <TableHead>{m.table.sku}</TableHead>
              <TableHead class="text-end">{m.table.price}</TableHead>
              <TableHead class="text-end">{m.table.cost}</TableHead>
              <TableHead>{m.table.status}</TableHead>
              <TableHead class="text-end">{m.table.actions}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each store.products as product (product.id)}
              <TableRow data-testid="product-row" class={product.archived ? "opacity-60" : ""}>
                <TableCell>
                  <div class="flex items-center gap-3">
                    <!-- A product without a photo shows nothing here: the row looks as it did before photos existed. -->
                    {#if product.image_file_id}
                      <FileImage api={filesApi} fileId={product.image_file_id} alt={fill(messages.files.photo.preview, { name: product.name })} class="size-9 shrink-0 rounded-md object-cover" />
                    {/if}
                    <div class="grid">
                      <span class="font-medium">{product.name}</span>
                      <span class="text-xs text-muted-foreground">{meta(product)}</span>
                    </div>
                  </div>
                </TableCell>
                <TableCell class="font-mono text-xs">{hasRealVariants(product) ? "" : skuOf(product)}</TableCell>
                <TableCell numeric>{priceLabel(product)}</TableCell>
                <TableCell numeric>{costLabel(product) ?? "–"}</TableCell>
                <TableCell>
                  <Badge variant={product.archived ? "secondary" : "success"}>{product.archived ? m.table.archived : m.table.active}</Badge>
                </TableCell>
                <TableCell class="text-end">
                  <Button size="sm" variant="ghost" onclick={() => edit(product)} aria-label={`${m.actions.edit} ${product.name}`}>{m.actions.edit}</Button>
                  {#if !product.archived}
                    <Button size="sm" variant="ghost" onclick={() => openGroups(product)} aria-label={fill(mm.attach.title, { name: product.name })}>
                      {mm.attach.action}{#if product.modifier_group_ids.length > 0}<span class="num text-muted-foreground">({product.modifier_group_ids.length})</span>{/if}
                    </Button>
                  {/if}
                  {#if multiOutlet && !product.archived}
                    <Button size="sm" variant="ghost" onclick={() => openPrices(product)} aria-label={`${m.outletPrices.action} ${product.name}`}>{m.outletPrices.action}</Button>
                  {/if}
                  {#if product.archived}
                    <Button size="sm" variant="ghost" disabled={working} onclick={() => setArchived(product, false)} aria-label={`${m.actions.restore} ${product.name}`}>{m.actions.restore}</Button>
                  {:else}
                    <Button size="sm" variant="ghost" onclick={() => askArchive(product)} aria-label={`${m.actions.archive} ${product.name}`}>{m.actions.archive}</Button>
                  {/if}
                </TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
      {#if store.nextCursor}
        <Button variant="outline" class="justify-self-center" disabled={store.loading} onclick={() => store.more()}>{m.loadMore}</Button>
      {/if}
    {/if}
  {/if}
</main>

<ProductSheet
  bind:open={sheetOpen}
  product={editing}
  categories={store.categories}
  {api}
  files={filesApi}
  onsaved={(product) => {
    store.put(product);
    void store.loadCategories();
  }}
/>

<ProductGroupsDialog bind:open={groupsOpen} product={groupsOf} api={modifiersApi} onsaved={(product) => store.put(product)} />

{#if multiOutlet}
  <OutletPricesDialog bind:open={pricesOpen} product={pricesOf} {api} />
{/if}

<CategorySheet bind:open={categoriesOpen} categories={store.categories} {api} onchanged={(category) => store.putCategory(category)} />

<Dialog bind:open={archiveOpen}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{fill(m.archiveDialog.title, { name: archiving?.name ?? "" })}</DialogTitle>
      <DialogDescription>{m.archiveDialog.body}</DialogDescription>
    </DialogHeader>
    {#if archiveError}
      <Alert variant="destructive" role="alert"><AlertDescription>{archiveError}</AlertDescription></Alert>
    {/if}
    <DialogFooter>
      <Button variant="outline" onclick={() => (archiveOpen = false)}>{m.actions.cancel}</Button>
      <Button variant="destructive" disabled={working} onclick={() => archiving && setArchived(archiving, true)}>{m.archiveDialog.confirm}</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>
