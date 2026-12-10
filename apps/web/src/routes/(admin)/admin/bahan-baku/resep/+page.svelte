<script lang="ts">
// Resep per menu: every menu (variant) with its recipe size and HPP; "Atur resep" opens the editor. The menu list
// comes from the HPP report (the server computes cost; it never goes to a device).
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import BowlFoodIcon from "phosphor-svelte/lib/BowlFood";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { type HppRow, type Ingredient, RecipesApi, recipesProblemText } from "#lib/recipes/api.js";
import RecipeSheet from "#lib/recipes/recipe-sheet.svelte";
import SectionNav from "#lib/recipes/section-nav.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.recipes;
const r = m.recipes;
const api = new RecipesApi(makeApiClient(), () => session.businessId);

let menus = $state<HppRow[]>([]);
let ingredients = $state<Ingredient[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let query = $state("");
let open = $state(false);
let editing = $state<HppRow | null>(null);

const canManage = $derived(session.can("recipes.manage"));
const notActive = $derived(problem?.code === "module_not_active");
const rows = $derived(
  menus.filter((x) => query.trim() === "" || label(x).toLowerCase().includes(query.trim().toLowerCase())),
);

onMount(() => void load());

async function load() {
  const [hpp, ings] = await Promise.all([api.hpp(), api.ingredients()]);
  loading = false;
  if (!hpp.ok) {
    problem = hpp.problem;
    return;
  }
  if (!ings.ok) {
    problem = ings.problem;
    return;
  }
  problem = null;
  menus = hpp.data.items;
  ingredients = ings.data.items;
}

function label(x: HppRow): string {
  return x.variant_name ? `${x.product_name} · ${x.variant_name}` : x.product_name;
}

function edit(x: HppRow) {
  editing = x;
  open = true;
}
</script>

<svelte:head><title>{m.tabs.recipes} · {m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />
  <SectionNav current="recipes" />

  {#if notActive}
    <Alert><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{problem.status === 403 ? r.noHppAccess : recipesProblemText(problem)}</AlertDescription></Alert>
  {:else if loading}
    <div class="grid gap-2" aria-label={r.loading}><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if menus.length === 0}
    <EmptyState icon={BowlFoodIcon} title={r.empty} description={r.emptyLead} testid="recipes-empty">
      {#snippet action()}<a class="text-[14px] underline" href="/admin/produk">{messages.shell.nav.products}</a>{/snippet}
    </EmptyState>
  {:else}
    {#if ingredients.length === 0}
      <Alert data-testid="recipes-need-ingredients"><AlertDescription>{r.needsIngredients} <a class="underline" href="/admin/bahan-baku">{m.tabs.ingredients}</a></AlertDescription></Alert>
    {/if}
    <Input class="max-w-xs" placeholder={r.search} aria-label={r.search} bind:value={query} data-testid="recipe-search" />
    {#if rows.length === 0}
      <p class="text-[14px] text-muted-foreground">{r.emptyFiltered}</p>
    {:else}
      <Table data-testid="recipes-table">
        <TableHeader>
          <TableRow>
            <TableHead>{r.table.menu}</TableHead>
            <TableHead class="hidden text-right sm:table-cell">{r.table.price}</TableHead>
            <TableHead>{r.table.recipe}</TableHead>
            <TableHead class="hidden text-right sm:table-cell">{r.table.hpp}</TableHead>
            <TableHead class="text-right">{r.table.actions}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each rows as x (x.variant_id)}
            <TableRow data-testid={`recipe-row-${x.variant_id}`}>
              <TableCell class="font-medium">{label(x)}</TableCell>
              <TableCell class="hidden text-right font-mono sm:table-cell">{formatIDR(x.price)}</TableCell>
              <TableCell class={x.ingredient_count === 0 ? "text-muted-foreground" : ""}>{x.ingredient_count === 0 ? r.none : fill(r.count, { count: String(x.ingredient_count) })}</TableCell>
              <TableCell class="hidden text-right font-mono sm:table-cell">{x.hpp === null ? "—" : formatIDR(x.hpp)}</TableCell>
              <TableCell class="text-right">
                {#if canManage}<Button size="sm" variant="outline" onclick={() => edit(x)} data-testid={`recipe-edit-${x.variant_id}`}>{r.edit}</Button>{/if}
              </TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    {/if}
  {/if}
</main>

<RecipeSheet bind:open menu={editing} {ingredients} {api} onsaved={() => void load()} />
