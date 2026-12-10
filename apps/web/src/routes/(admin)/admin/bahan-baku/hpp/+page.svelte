<script lang="ts">
// HPP per menu, computed by the server from recipes and current ingredient prices. Only menus with a recipe.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import CalculatorIcon from "phosphor-svelte/lib/Calculator";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { type HppRow, RecipesApi, recipesProblemText } from "#lib/recipes/api.js";
import SectionNav from "#lib/recipes/section-nav.svelte";
import { bpText } from "#lib/recipes/units.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.recipes;
const h = m.hpp;
const api = new RecipesApi(makeApiClient(), () => session.businessId);

let rows = $state<HppRow[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);

const withRecipe = $derived(rows.filter((r) => r.hpp !== null));
const notActive = $derived(problem?.code === "module_not_active");

onMount(async () => {
  const result = await api.hpp();
  loading = false;
  if (!result.ok) {
    problem = result.problem;
    return;
  }
  rows = result.data.items;
});

function name(r: HppRow): string {
  return r.variant_name ? `${r.product_name} · ${r.variant_name}` : r.product_name;
}
</script>

<svelte:head><title>{m.tabs.hpp} · {m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={h.lead} />
  <SectionNav current="hpp" />

  {#if notActive}
    <Alert><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{problem.status === 403 ? m.recipes.noHppAccess : recipesProblemText(problem)}</AlertDescription></Alert>
  {:else if loading}
    <div class="grid gap-2" aria-label={h.loading}><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if withRecipe.length === 0}
    <EmptyState icon={CalculatorIcon} title={h.empty} description={h.emptyLead} testid="hpp-empty">
      {#snippet action()}<a class="text-[14px] underline" href="/admin/bahan-baku/resep">{m.tabs.recipes}</a>{/snippet}
    </EmptyState>
  {:else}
    <Table data-testid="hpp-table">
      <TableHeader>
        <TableRow>
          <TableHead>{h.table.menu}</TableHead>
          <TableHead class="text-right">{h.table.price}</TableHead>
          <TableHead class="text-right">{h.table.hpp}</TableHead>
          <TableHead class="text-right">{h.table.margin}</TableHead>
          <TableHead class="text-right">{h.table.percent}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {#each withRecipe as r (r.variant_id)}
          <TableRow data-testid={`hpp-row-${r.variant_id}`}>
            <TableCell class="font-medium">{name(r)}</TableCell>
            <TableCell class="text-right font-mono">{formatIDR(r.price)}</TableCell>
            <TableCell class="text-right font-mono">{formatIDR(r.hpp ?? 0)}</TableCell>
            <TableCell class="text-right font-mono {(r.margin ?? 0) < 0 ? 'text-destructive-text' : ''}">{formatIDR(r.margin ?? 0)}</TableCell>
            <TableCell class="text-right">
              {#if (r.margin ?? 0) < 0}<Badge variant="destructive">{h.loss}</Badge>{:else}<span class="font-mono">{bpText(r.margin_bp)}</span>{/if}
            </TableCell>
          </TableRow>
        {/each}
      </TableBody>
    </Table>
  {/if}
</main>
