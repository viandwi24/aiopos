<script lang="ts">
// Satuan dan grosir (PAR-06): the goods that have units or wholesale tiers, and a search to set up another one.
// Without any setup the cashier is as without the module.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { CatalogApi } from "#lib/catalog/api.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { UnitsApi, type UnitsSummary, unitsProblemText } from "#lib/units/api.js";
import UnitSheet from "#lib/units/unit-sheet.svelte";

const m = messages.units;
const client = makeApiClient();
const api = new UnitsApi(client, () => session.businessId);
const catalog = new CatalogApi(client, () => session.businessId);

let items = $state<UnitsSummary[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let sheetOpen = $state(false);
let editing = $state<string | null>(null);
let picking = $state(false);
let query = $state("");
let found = $state<{ variantId: string; label: string }[]>([]);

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

function edit(variantId: string) {
  editing = variantId;
  sheetOpen = true;
  picking = false;
}

async function search() {
  const result = await catalog.listProducts({ q: query.trim() });
  if (!result.ok) return;
  found = (result.data.items ?? []).flatMap((p) =>
    p.variants
      .filter((v) => !v.archived)
      .map((v) => ({
        variantId: v.id,
        label: p.variants.length > 1 ? `${p.name} · ${v.name}` : p.name,
      })),
  );
}

async function remove(it: UnitsSummary) {
  const result = await api.remove(it.variant_id);
  if (!result.ok) {
    toast.error(unitsProblemText(result.problem));
    return;
  }
  toast.success(fill(m.list.removed, { name: it.product_name }));
  await load();
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canManage && !notActive && !forbidden}<Button onclick={() => (picking = !picking)} data-testid="units-add">{m.list.add}</Button>{/if}
    {/snippet}
  </PageHeader>
  {#if notActive}
    <Alert data-testid="units-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{unitsProblemText(problem)}</AlertDescription></Alert>
  {:else}
    {#if picking}
      <section class="grid gap-2 rounded-lg border border-border p-3" data-testid="units-picker">
        <h2 class="text-[14px] font-medium">{m.pick.title}</h2>
        <form onsubmit={(e) => { e.preventDefault(); void search(); }}>
          <Input placeholder={m.pick.search} bind:value={query} />
        </form>
        <ul class="grid gap-1">
          {#each found as f (f.variantId)}
            <li><Button variant="ghost" class="w-full justify-start" onclick={() => edit(f.variantId)}>{f.label}</Button></li>
          {:else}
            <li class="text-[13px] text-muted-foreground">{m.pick.none}</li>
          {/each}
        </ul>
      </section>
    {/if}
    {#if loading}
      <Skeleton class="h-24 w-full" />
    {:else if items.length === 0}
      <EmptyState title={m.list.empty} description={m.list.emptyLead} />
    {:else}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{m.list.product}</TableHead>
            <TableHead>{m.list.base}</TableHead>
            <TableHead>{m.list.units}</TableHead>
            <TableHead>{m.list.tiers}</TableHead>
            <TableHead></TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each items as it (it.variant_id)}
            <TableRow data-testid="units-row">
              <TableCell>{it.product_name}{it.variant_name ? ` · ${it.variant_name}` : ""} <span class="num text-muted-foreground">{formatIDR(it.base_price)}</span></TableCell>
              <TableCell>{it.base_unit}</TableCell>
              <TableCell class="num">{it.units_count}</TableCell>
              <TableCell class="num">{it.tiers_count}</TableCell>
              <TableCell class="text-right">
                {#if canManage}
                  <Button variant="ghost" size="sm" onclick={() => edit(it.variant_id)}>{m.list.edit}</Button>
                  <Button variant="ghost" size="sm" onclick={() => remove(it)}>{m.list.remove}</Button>
                {/if}
              </TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    {/if}
  {/if}
</main>

<UnitSheet bind:open={sheetOpen} variantId={editing} {api} onsaved={() => void load()} />
