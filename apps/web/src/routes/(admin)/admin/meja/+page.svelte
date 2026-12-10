<script lang="ts">
// Meja (MOD-01): the tables of an outlet. Nothing is required before the cashier can use it: add "Meja 1..10" in
// one step, areas are optional. Archiving a table that has an open bill is refused by the server.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import TableIcon from "phosphor-svelte/lib/Table";
import { untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { businessStore } from "#lib/shell/instance.js";
import { type Area, type FloorTable, TablesApi, tablesProblemText } from "#lib/tables/api.js";
import { batchNames, nameTaken, nextNumber, parseSeats, validName } from "#lib/tables/rules.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.tables;
const api = new TablesApi(makeApiClient(), () => session.businessId);

let outlet = $state<string | null>(null);
let areas = $state<Area[]>([]);
let tables = $state<FloorTable[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let formError = $state<string | null>(null);
let busy = $state(false);

let prefix = $state("Meja");
let count = $state("10");
let seats = $state("");
let areaId = $state("");
let areaName = $state("");
let renaming = $state<string | null>(null);
let renameTo = $state("");
let run = 0;

const outlets = $derived(businessStore.outlets);
const canManage = $derived(session.can("tables.manage"));
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403 && !notActive);
const start = $derived(
  nextNumber(
    prefix,
    tables.map((t) => t.name),
  ),
);
const names = $derived(batchNames(prefix, start, Number(count.trim())));
const groups = $derived.by(() => {
  const out: { id: string; name: string | null; items: FloorTable[] }[] = areas.map((a) => ({
    id: a.id,
    name: a.name,
    items: tables.filter((t) => t.area_id === a.id),
  }));
  const loose = tables.filter((t) => t.area_id === null);
  if (loose.length > 0) out.push({ id: "", name: null, items: loose });
  return out.filter((g) => g.items.length > 0);
});

// Opened directly (refresh), the outlets arrive after mount: wait for them, then pick the first.
$effect(() => {
  if (!businessStore.ready || outlet !== null) return;
  outlet = outlets[0]?.id ?? null;
  untrack(() => void load());
});

async function load() {
  const mine = ++run;
  if (!outlet) {
    loading = false;
    return;
  }
  loading = true;
  const r = await api.floor(outlet);
  if (mine !== run) return;
  loading = false;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  areas = r.data.areas;
  tables = r.data.tables;
}

function fail(p: ApiProblem) {
  formError = tablesProblemText(p);
}

async function addTables(event: SubmitEvent) {
  event.preventDefault();
  if (busy || !outlet) return;
  formError = null;
  const seatsValue = parseSeats(seats);
  if (seatsValue === undefined) {
    formError = m.quick.invalidSeats;
    return;
  }
  if (!names) {
    formError = m.quick.invalid;
    return;
  }
  busy = true;
  const items = names.map((name) => ({
    id: uuidv7(),
    name,
    seats: seatsValue,
    area_id: areaId === "" ? null : areaId,
  }));
  const r = await api.createTables(outlet, items);
  busy = false;
  if (!r.ok) return fail(r.problem);
  toast.success(fill(m.quick.added, { count: String(items.length) }));
  await load();
}

async function addArea(event: SubmitEvent) {
  event.preventDefault();
  if (busy || !outlet) return;
  formError = null;
  if (
    !validName(areaName) ||
    nameTaken(
      areaName,
      areas.map((a) => a.name),
    )
  ) {
    formError = m.areas.invalid;
    return;
  }
  busy = true;
  const r = await api.createArea({ id: uuidv7(), outlet_id: outlet, name: areaName.trim() });
  busy = false;
  if (!r.ok) return fail(r.problem);
  toast.success(fill(m.areas.added, { name: areaName.trim() }));
  areaName = "";
  await load();
}

async function archiveArea(a: Area) {
  const r = await api.archiveArea(a.id);
  if (!r.ok) return void toast.error(tablesProblemText(r.problem));
  toast.success(fill(m.areas.archived, { name: a.name }));
  await load();
}

async function rename(t: FloorTable) {
  if (!validName(renameTo)) return void toast.error(m.list.invalidName);
  const r = await api.updateTable(t.id, { name: renameTo.trim() });
  if (!r.ok) return void toast.error(tablesProblemText(r.problem));
  toast.success(m.list.renamed);
  renaming = null;
  await load();
}

async function archive(t: FloorTable) {
  const r = await api.archiveTable(t.id);
  if (!r.ok) return void toast.error(tablesProblemText(r.problem));
  toast.success(fill(m.list.archived, { name: t.name }));
  await load();
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if outlets.length > 1}
        <label class="flex items-center gap-2 text-[13px]">
          {m.outlet}
          <select class="h-9 rounded-md border border-border bg-background px-2" bind:value={outlet} onchange={() => void load()} data-testid="tables-outlet">
            {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
          </select>
        </label>
      {/if}
    {/snippet}
  </PageHeader>

  {#if notActive}
    <Alert data-testid="tables-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{tablesProblemText(problem)}</AlertDescription></Alert>
  {:else if loading}
    <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
  {:else}
    {#if formError}
      <Alert variant="destructive" role="alert" data-testid="tables-error"><AlertDescription>{formError}</AlertDescription></Alert>
    {/if}
    {#if canManage}
      <form class="grid gap-3 rounded-lg border border-border bg-card p-4 sm:grid-cols-[1fr_96px_120px_auto]" onsubmit={addTables} novalidate data-testid="tables-quick">
        <label class="grid gap-1 text-[13px] font-medium">{m.quick.prefix}<Input bind:value={prefix} maxlength={30} autocomplete="off" data-testid="tables-prefix" /></label>
        <label class="grid gap-1 text-[13px] font-medium">{m.quick.count}<Input bind:value={count} inputmode="numeric" autocomplete="off" class="font-mono" data-testid="tables-count" /></label>
        <label class="grid gap-1 text-[13px] font-medium">{m.quick.seats}<Input bind:value={seats} inputmode="numeric" autocomplete="off" class="font-mono" data-testid="tables-seats" /></label>
        <div class="flex items-end"><Button type="submit" disabled={busy} data-testid="tables-add">{m.quick.submit}</Button></div>
        {#if areas.length > 0}
          <label class="grid gap-1 text-[13px] font-medium sm:col-span-4">{m.quick.area}
            <select class="h-9 rounded-md border border-border bg-background px-2" bind:value={areaId} data-testid="tables-area">
              <option value="">{m.quick.noArea}</option>
              {#each areas as a (a.id)}<option value={a.id}>{a.name}</option>{/each}
            </select>
          </label>
        {/if}
        <p class="text-[13px] text-muted-foreground sm:col-span-4" data-testid="tables-preview">
          {#if names && names.length > 1}{fill(m.quick.preview, { first: names[0] ?? "", last: names[names.length - 1] ?? "" })}{:else if names}{fill(m.quick.previewOne, { first: names[0] ?? "" })}{:else}{m.quick.invalid}{/if}
        </p>
      </form>
    {/if}

    {#if tables.length === 0}
      <EmptyState icon={TableIcon} title={m.empty} description={m.emptyLead} testid="tables-empty" />
    {:else}
      <div class="grid gap-4" data-testid="tables-list">
        {#each groups as g (g.id)}
          <section class="grid gap-2">
            <h2 class="text-[13px] font-semibold text-foreground-2">{g.name ?? m.list.noArea}</h2>
            <ul class="grid gap-2">
              {#each g.items as t (t.id)}
                <li class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card px-4 py-3" data-testid={`table-row-${t.id}`}>
                  {#if renaming === t.id}
                    <form class="flex gap-2" onsubmit={(e) => { e.preventDefault(); void rename(t); }}>
                      <Input bind:value={renameTo} maxlength={40} autocomplete="off" aria-label={m.list.rename} data-testid="table-rename" />
                      <Button type="submit" size="sm">{m.list.save}</Button>
                      <Button type="button" size="sm" variant="ghost" onclick={() => (renaming = null)}>{m.list.cancel}</Button>
                    </form>
                  {:else}
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="text-[15px] font-medium">{t.name}</span>
                      <Badge variant={t.status === "occupied" ? "default" : "secondary"}>{m.list.status[t.status]}</Badge>
                      {#if t.seats}<span class="text-[13px] text-muted-foreground">{fill(m.list.seats, { count: String(t.seats) })}</span>{/if}
                    </div>
                    {#if canManage}
                      <div class="flex gap-1.5">
                        <Button size="sm" variant="ghost" onclick={() => { renaming = t.id; renameTo = t.name; }}>{m.list.rename}</Button>
                        <Button size="sm" variant="ghost" disabled={t.status === "occupied"} title={t.status === "occupied" ? m.list.inUse : undefined} onclick={() => void archive(t)}>{m.list.archive}</Button>
                      </div>
                    {/if}
                  {/if}
                </li>
              {/each}
            </ul>
          </section>
        {/each}
      </div>
    {/if}

    {#if canManage}
      <section class="grid gap-2 rounded-lg border border-border bg-card p-4" data-testid="tables-areas">
        <h2 class="text-[15px] font-semibold">{m.areas.title}</h2>
        {#if areas.length === 0}<p class="text-[13px] text-muted-foreground">{m.areas.none}</p>{/if}
        <ul class="flex flex-wrap gap-2">
          {#each areas as a (a.id)}
            <li class="flex items-center gap-1 rounded-md border border-border px-2 py-1 text-[14px]">{a.name}
              <Button size="sm" variant="ghost" onclick={() => void archiveArea(a)} aria-label={`${m.areas.archive} ${a.name}`}>{m.areas.archive}</Button>
            </li>
          {/each}
        </ul>
        <form class="flex gap-2" onsubmit={addArea} novalidate>
          <Input bind:value={areaName} placeholder={m.areas.placeholder} aria-label={m.areas.name} maxlength={40} autocomplete="off" data-testid="area-name" />
          <Button type="submit" variant="outline" disabled={busy} data-testid="area-add">{m.areas.add}</Button>
        </form>
      </section>
    {/if}
  {/if}
</main>
