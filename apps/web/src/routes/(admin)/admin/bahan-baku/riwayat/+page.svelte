<script lang="ts">
// Riwayat bahan baku: every movement of the ingredient ledger, newest first, 50 at a time.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ClockCounterClockwiseIcon from "phosphor-svelte/lib/ClockCounterClockwise";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { type Ingredient, type Movement, RecipesApi, recipesProblemText } from "#lib/recipes/api.js";
import SectionNav from "#lib/recipes/section-nav.svelte";
import { formatCount } from "#lib/recipes/units.js";
import { businessStore } from "#lib/shell/instance.js";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";

const m = messages.recipes;
const h = m.history;
const PAGE = 50;
const api = new RecipesApi(makeApiClient(), () => session.businessId);

let ingredients = $state<Ingredient[]>([]);
let ingredient = $state("");
let items = $state<Movement[]>([]);
let more = $state(false);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let run = 0;

const tz = $derived(businessStore.timezone);
const notActive = $derived(problem?.code === "module_not_active");

onMount(() => {
  void api.ingredients({ includeArchived: true }).then((r) => {
    if (r.ok) ingredients = r.data.items;
  });
});

$effect(() => {
  void ingredient;
  void load(false);
});

async function load(append: boolean) {
  const mine = ++run;
  loading = true;
  const offset = append ? items.length : 0;
  const result = await api.movements({
    ...(ingredient ? { ingredient_id: ingredient } : {}),
    offset,
    limit: PAGE,
  });
  if (mine !== run) return;
  loading = false;
  if (!result.ok) {
    problem = result.problem;
    return;
  }
  problem = null;
  items = append ? [...items, ...result.data.items] : result.data.items;
  more = result.data.items.length === PAGE;
}

function change(mv: Movement): string {
  return `${mv.qty_delta > 0 ? "+" : ""}${formatCount(mv.qty_delta)} ${m.units[mv.unit]}`;
}
</script>

<svelte:head><title>{h.table.when} · {m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={h.lead} />
  <SectionNav current="history" />

  {#if notActive}
    <Alert><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{recipesProblemText(problem)}</AlertDescription></Alert>
  {:else}
    <Select label={h.ingredient} bind:value={ingredient} class="max-w-xs" data-testid="history-ingredient">
      <option value="">{h.allIngredients}</option>
      {#each ingredients as i (i.id)}<option value={i.id}>{i.name}</option>{/each}
    </Select>
    {#if loading && items.length === 0}
      <div class="grid gap-2" aria-label={h.loading}><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
    {:else if items.length === 0}
      <EmptyState icon={ClockCounterClockwiseIcon} title={h.empty} description={h.emptyLead} testid="history-empty" />
    {:else}
      <Table data-testid="history-table">
        <TableHeader>
          <TableRow>
            <TableHead>{h.table.when}</TableHead>
            <TableHead>{h.table.ingredient}</TableHead>
            <TableHead class="text-right">{h.table.change}</TableHead>
            <TableHead>{h.table.reason}</TableHead>
            <TableHead class="hidden sm:table-cell">{h.table.note}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each items as mv (mv.id)}
            <TableRow>
              <TableCell class="whitespace-nowrap">{dateTimeIn(mv.created_at, tz)}</TableCell>
              <TableCell class="font-medium">{mv.ingredient_name}</TableCell>
              <TableCell class="text-right font-mono {mv.qty_delta < 0 ? 'text-destructive-text' : 'text-success-text'}">{change(mv)}</TableCell>
              <TableCell><Badge variant={mv.qty_delta < 0 ? "secondary" : "success"}>{h.reasons[mv.reason]}</Badge></TableCell>
              <TableCell class="hidden text-muted-foreground sm:table-cell">{mv.note ?? ""}</TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
      {#if more}
        <div><Button variant="outline" disabled={loading} onclick={() => void load(true)}>{h.more}</Button></div>
      {/if}
    {/if}
  {/if}
</main>
