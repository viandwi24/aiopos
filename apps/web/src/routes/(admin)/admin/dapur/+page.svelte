<script lang="ts">
// Dapur (MOD-02): the stations of the kitchen screen. Nothing is required: a station "Dapur" exists as soon as the
// first order comes in. This page is only for a second place (a Bar), its categories and its printer.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import CookingPotIcon from "phosphor-svelte/lib/CookingPot";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { CatalogApi } from "#lib/catalog/api.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import type { Category } from "#lib/catalog/summary.js";
import { fill } from "#lib/catalog/text.js";
import { KitchenApi, kitchenProblemText, type Station } from "#lib/kitchen/api.js";
import StationSheet from "#lib/kitchen/station-sheet.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.kitchen;
const client = makeApiClient();
const api = new KitchenApi(client, () => session.businessId);
const catalog = new CatalogApi(client, () => session.businessId ?? "");

let stations = $state<Station[]>([]);
let categories = $state<Category[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let sheetOpen = $state(false);
let editing = $state<Station | null>(null);

const canManage = $derived(session.can("kitchen.manage"));
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403);
const names = $derived(new Map(categories.map((c) => [c.id, c.name])));

onMount(() => void load());

async function load() {
  loading = true;
  const [list, cats] = await Promise.all([api.stations(), catalog.listCategories()]);
  loading = false;
  if (!list.ok) {
    stations = [];
    problem = list.problem;
    return;
  }
  problem = null;
  stations = list.data.items;
  categories = cats.ok ? (cats.data.items ?? []) : [];
}

function categoriesText(s: Station): string {
  const list = s.category_ids.map((id) => names.get(id)).filter((n): n is string => n !== undefined);
  return list.length === 0 ? m.categoriesNone : fill(m.categoriesOf, { names: list.join(", ") });
}

function openAdd() {
  editing = null;
  sheetOpen = true;
}
function openEdit(s: Station) {
  editing = s;
  sheetOpen = true;
}

async function archive(s: Station) {
  const result = await api.updateStation(s.id, { archived: true });
  if (!result.ok) {
    toast.error(kitchenProblemText(result.problem));
    return;
  }
  toast.success(fill(m.archived, { name: s.name }));
  void load();
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canManage && !notActive && !forbidden}
        <Button onclick={openAdd} data-testid="station-add">{m.add}</Button>
      {/if}
    {/snippet}
  </PageHeader>

  {#if notActive}
    <Alert data-testid="kitchen-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{kitchenProblemText(problem)}</AlertDescription></Alert>
  {:else if loading}
    <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
  {:else if stations.length === 0}
    <EmptyState icon={CookingPotIcon} title={m.empty} description={m.emptyLead} testid="stations-empty">
      {#snippet action()}{#if canManage}<Button onclick={openAdd}>{m.add}</Button>{/if}{/snippet}
    </EmptyState>
  {:else}
    <ul class="grid gap-2" data-testid="station-list">
      {#each stations as s (s.id)}
        <li class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card p-4" data-testid={`station-row-${s.id}`}>
          <div class="grid gap-1">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-[15px] font-medium">{s.name}</span>
              {#if s.is_default}<Badge variant="secondary">{m.defaultBadge}</Badge>{/if}
              {#if s.auto_print}<Badge variant="success">{m.autoPrint}</Badge>{/if}
            </div>
            <p class="text-[13px] text-foreground-2">{categoriesText(s)}</p>
            <p class="text-[13px] text-muted-foreground">
              {s.printer_name === "" ? m.noPrinter : fill(m.printerOf, { name: s.printer_name })} · {fill(m.lateAfter, { min: String(s.late_after_min) })}
            </p>
          </div>
          {#if canManage}
            <div class="flex gap-1.5">
              <Button size="sm" variant="ghost" onclick={() => openEdit(s)}>{m.edit}</Button>
              {#if stations.length > 1}
                <Button size="sm" variant="ghost" onclick={() => void archive(s)}>{m.archive}</Button>
              {/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</main>

<StationSheet bind:open={sheetOpen} station={editing} {categories} {api} onsaved={() => void load()} />
