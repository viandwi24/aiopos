<script lang="ts">
// Paket (PAR-17): the products sold as bundles, how many the lowest component can still make, and a sheet to make
// or change one. Without any bundle the cashier is as without the module.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { type Bundle, BundlesApi, bundlesProblemText } from "#lib/bundles/api.js";
import BundleSheet from "#lib/bundles/bundle-sheet.svelte";
import { CatalogApi } from "#lib/catalog/api.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.bundles;
const client = makeApiClient();
const api = new BundlesApi(client, () => session.businessId);
const catalog = new CatalogApi(client, () => session.businessId);

let items = $state<Bundle[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let sheetOpen = $state(false);
let editing = $state<string | null>(null);

const canManage = $derived(session.can("catalog.manage"));
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);

onMount(() => void load());

async function load() {
  loading = true;
  const result = await api.list();
  loading = false;
  if (!result.ok) {
    problem = result.problem;
    return;
  }
  items = result.data.items;
}

function edit(productId: string | null) {
  editing = productId;
  sheetOpen = true;
}

async function remove(b: Bundle) {
  const result = await api.remove(b.product_id);
  if (!result.ok) {
    toast.error(bundlesProblemText(result.problem));
    return;
  }
  toast.success(fill(m.list.removed, { name: b.product_name }));
  await load();
}

const itemsText = (b: Bundle) =>
  b.components
    .map((c) => `${c.qty} × ${c.variant_name ? `${c.product_name} ${c.variant_name}` : c.product_name}`)
    .join(", ");
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canManage && !notActive && !forbidden}<Button onclick={() => edit(null)} data-testid="bundles-add">{m.list.add}</Button>{/if}
    {/snippet}
  </PageHeader>
  {#if notActive}
    <Alert data-testid="bundles-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{bundlesProblemText(problem)}</AlertDescription></Alert>
  {:else if loading}
    <Skeleton class="h-24 w-full" />
  {:else if items.length === 0}
    <EmptyState title={m.list.empty} description={m.list.emptyLead} />
  {:else}
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>{m.list.name}</TableHead>
          <TableHead>{m.list.items}</TableHead>
          <TableHead class="text-right">{m.list.price}</TableHead>
          <TableHead class="text-right">{m.list.cost}</TableHead>
          <TableHead class="text-right">{m.list.available}</TableHead>
          <TableHead></TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {#each items as b (b.product_id)}
          <TableRow data-testid="bundles-row">
            <TableCell>{b.product_name}</TableCell>
            <TableCell class="text-[13px] text-muted-foreground">{itemsText(b)}</TableCell>
            <TableCell class="num text-right">{formatIDR(b.price)}</TableCell>
            <TableCell class="num text-right">{b.cost_complete ? formatIDR(b.cost_total) : fill(m.list.costPartial, { amount: formatIDR(b.cost_total) })}</TableCell>
            <TableCell class="num text-right">{b.available === null ? m.list.availableNone : b.available}</TableCell>
            <TableCell class="text-right">
              {#if canManage}
                <Button variant="ghost" size="sm" onclick={() => edit(b.product_id)}>{m.list.edit}</Button>
                <Button variant="ghost" size="sm" onclick={() => remove(b)}>{m.list.remove}</Button>
              {/if}
            </TableCell>
          </TableRow>
        {/each}
      </TableBody>
    </Table>
  {/if}
</main>

<BundleSheet bind:open={sheetOpen} productId={editing} {api} {catalog} onsaved={() => void load()} />
