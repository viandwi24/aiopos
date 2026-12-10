<script lang="ts">
// Bahan baku (MOD-03): every ingredient with its balance and state. "Tambah bahan" is the first action; "Stok" opens
// barang masuk / penyesuaian / hitung fisik. Everything but name and unit is optional.
import { formatIDR, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import CarrotIcon from "phosphor-svelte/lib/Carrot";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { type Ingredient, RecipesApi, recipesProblemText } from "#lib/recipes/api.js";
import IngredientSheet from "#lib/recipes/ingredient-sheet.svelte";
import MoveSheet from "#lib/recipes/move-sheet.svelte";
import SectionNav from "#lib/recipes/section-nav.svelte";
import { formatAmount, fromCostPerK } from "#lib/recipes/units.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.recipes;
const t = m.ingredients;
const api = new RecipesApi(makeApiClient(), () => session.businessId);

let items = $state<Ingredient[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let query = $state("");
let show = $state<"all" | "low">("all");
let archived = $state(false);
let editOpen = $state(false);
let moveOpen = $state(false);
let editing = $state<Ingredient | null>(null);
let moving = $state<Ingredient | null>(null);
let run = 0;

const canManage = $derived(session.can("recipes.manage"));
const rows = $derived(
  items.filter(
    (i) =>
      (show === "all" || i.low) &&
      (query.trim() === "" || i.name.toLowerCase().includes(query.trim().toLowerCase())),
  ),
);
const lowCount = $derived(items.filter((i) => i.low && !i.archived).length);
const showOptions = $derived([
  { value: "all" as const, label: t.filters.all },
  { value: "low" as const, label: t.filters.low, count: lowCount },
]);
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);

onMount(() => void load());

async function load() {
  const mine = ++run;
  loading = true;
  const result = await api.ingredients({ includeArchived: archived });
  if (mine !== run) return;
  loading = false;
  if (!result.ok) {
    items = [];
    problem = result.problem;
    return;
  }
  problem = null;
  items = result.data.items;
}

function priceText(i: Ingredient): string {
  if (i.cost_per_k === null || i.cost_per_k === 0) return t.noPrice;
  const p = fromCostPerK(i.unit, i.cost_per_k);
  if (p === null) return `${formatIDR(i.cost_per_k)} / 1.000 ${m.units.pcs}`;
  return fill(t.priceOf, { price: formatIDR(p), unit: m.priceUnits[i.unit] });
}

function stateOf(i: Ingredient): "archived" | "negative" | "low" | "ok" {
  return i.archived ? "archived" : i.negative ? "negative" : i.low ? "low" : "ok";
}
const tone = { archived: "secondary", negative: "destructive", low: "warning", ok: "success" } as const;

function openAdd() {
  editing = null;
  editOpen = true;
}
function openEdit(i: Ingredient) {
  editing = i;
  editOpen = true;
}
function openMove(i: Ingredient) {
  moving = i;
  moveOpen = true;
}

async function setArchived(i: Ingredient, value: boolean) {
  const result = await api.updateIngredient(i.id, { archived: value });
  if (!result.ok) {
    toast.error(recipesProblemText(result.problem));
    return;
  }
  toast.success(fill(value ? t.archived : t.unarchived, { name: i.name }));
  void load();
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canManage && !notActive && !forbidden}
        <Button onclick={openAdd} data-testid="ingredient-add">{t.add}</Button>
      {/if}
    {/snippet}
  </PageHeader>
  <SectionNav current="ingredients" />

  {#if notActive}
    <Alert data-testid="recipes-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{recipesProblemText(problem)}</AlertDescription></Alert>
  {:else if loading}
    <div class="grid gap-2" aria-label={t.loading}><Skeleton class="h-9" /><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
  {:else if items.length === 0}
    <EmptyState icon={CarrotIcon} title={t.empty} description={t.emptyLead} testid="ingredients-empty">
      {#snippet action()}{#if canManage}<Button onclick={openAdd}>{t.add}</Button>{/if}{/snippet}
    </EmptyState>
  {:else}
    <div class="flex flex-wrap items-center gap-3">
      <Input class="max-w-xs" placeholder={t.search} aria-label={t.search} bind:value={query} data-testid="ingredient-search" />
      <SegmentedControl size="compact" label={t.filters.all} options={showOptions} value={show} onchange={(v: "all" | "low") => (show = v)} testid="ingredient-filter" />
      <label class="flex items-center gap-2 text-[13px] text-foreground-2">
        <input type="checkbox" bind:checked={archived} onchange={() => void load()} />{t.includeArchived}
      </label>
    </div>
    {#if rows.length === 0}
      <p class="text-[14px] text-muted-foreground">{t.emptyFiltered}</p>
    {:else}
      <Table data-testid="ingredient-table">
        <TableHeader>
          <TableRow>
            <TableHead>{t.table.name}</TableHead>
            <TableHead class="text-right">{t.table.onHand}</TableHead>
            <TableHead class="hidden text-right sm:table-cell">{t.table.min}</TableHead>
            {#if canManage}<TableHead class="hidden md:table-cell">{t.table.price}</TableHead>{/if}
            <TableHead>{t.table.status}</TableHead>
            <TableHead class="text-right">{t.table.actions}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each rows as i (i.id)}
            {@const st = stateOf(i)}
            <TableRow data-testid={`ingredient-row-${i.id}`}>
              <TableCell class="font-medium">{i.name}</TableCell>
              <TableCell class="text-right font-mono {st === 'negative' ? 'text-destructive-text' : st === 'low' ? 'text-warning-text' : ''}">{formatAmount(i.on_hand, i.unit)}</TableCell>
              <TableCell class="hidden text-right font-mono sm:table-cell">{i.min_qty > 0 ? formatAmount(i.min_qty, i.unit) : "—"}</TableCell>
              {#if canManage}<TableCell class="hidden md:table-cell">{priceText(i)}</TableCell>{/if}
              <TableCell><Badge variant={tone[st]}>{t.status[st]}</Badge></TableCell>
              <TableCell class="text-right">
                <div class="flex justify-end gap-1.5">
                  {#if !i.archived}<Button size="sm" variant="outline" onclick={() => openMove(i)} data-testid={`ingredient-move-${i.id}`}>{t.move}</Button>{/if}
                  {#if canManage}
                    <Button size="sm" variant="ghost" onclick={() => openEdit(i)}>{t.edit}</Button>
                    <Button size="sm" variant="ghost" onclick={() => void setArchived(i, !i.archived)}>{i.archived ? t.unarchive : t.archive}</Button>
                  {/if}
                </div>
              </TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    {/if}
  {/if}
</main>

<IngredientSheet bind:open={editOpen} ingredient={editing} {api} onsaved={() => void load()} />
<MoveSheet bind:open={moveOpen} ingredient={moving} {api} onsaved={() => void load()} />
