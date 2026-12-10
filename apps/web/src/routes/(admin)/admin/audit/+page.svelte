<script lang="ts">
// Audit log (CORE-35, A-16): owner and manager (`audit.view`). Read only: there is no button or call to change or
// delete an entry. Filters by days, action, person and outlet; pages with the server's cursor.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ListChecksIcon from "phosphor-svelte/lib/ListChecks";
import { onMount, untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { session } from "#lib/api/session.svelte.js";
import { type AuditEntry, DataApi } from "#lib/data/api.js";
import {
  type AuditFilter,
  actionLabel,
  actorLabel,
  auditProblemText,
  auditQuery,
  defaultAuditFilter,
  detailLines,
  isAuditFiltered,
  KNOWN_ACTIONS,
  whereLabel,
} from "#lib/data/audit.js";
import { dayIn } from "#lib/home/summary.js";
import { businessStore } from "#lib/shell/instance.js";
import { type Person, toPerson } from "#lib/staff/api.js";
import { clockIn, dateIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.data.audit;
const f = m.filters;
const api = new DataApi(makeApiClient(), () => session.businessId);
const list = new CursorList<AuditEntry>(auditProblemText);

let filter = $state<AuditFilter | null>(null);
let filterError = $state<string | null>(null);
let people = $state<Person[]>([]);
let open = $state<Record<string, boolean>>({});

const tz = $derived(businessStore.timezone);
const today = $derived(dayIn(tz));
const outlets = $derived(businessStore.outlets);

onMount(() => {
  // The person filter needs the staff list; without `staff.manage` it is simply not offered.
  void api.staff().then((r) => {
    if (r.ok) people = (r.data.items ?? []).flatMap((raw) => toPerson(raw) ?? []);
  });
});

$effect(() => {
  if (!businessStore.ready || filter !== null) return;
  filter = defaultAuditFilter(today);
});

$effect(() => {
  if (!filter) return;
  const current = { ...filter };
  untrack(() => apply(current));
});

function apply(current: AuditFilter) {
  const q = auditQuery(current);
  if (!q.ok) {
    filterError = q.error;
    list.clear();
    return;
  }
  filterError = null;
  open = {};
  void list.refresh((cursor) =>
    api
      .audit(q.query, cursor)
      .then((r) => (r.ok ? { ...r, data: { items: r.data.items, next_cursor: r.data.next_cursor } } : r)),
  );
}

const forbidden = $derived(list.problem?.status === 403 && list.problem.code !== "outlet_out_of_scope");
const selectClass =
  "h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
const dateClass =
  "h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />

  {#if filter}
    <section aria-label={f.label} class="grid gap-3 rounded-xl border border-border bg-card p-3">
      <div class="flex flex-wrap items-end gap-3">
        <label class="grid gap-1 text-[13px] font-medium">
          {f.from}
          <input type="date" class={dateClass} max={filter.to || undefined} bind:value={filter.from} data-testid="audit-from" />
        </label>
        <label class="grid gap-1 text-[13px] font-medium">
          {f.to}
          <input type="date" class={dateClass} min={filter.from || undefined} bind:value={filter.to} data-testid="audit-to" />
        </label>
        <label class="grid gap-1 text-[13px] font-medium">
          {f.action}
          <select class={selectClass} bind:value={filter.action} data-testid="audit-action">
            <option value="">{f.allActions}</option>
            {#each KNOWN_ACTIONS as action (action)}<option value={action}>{actionLabel(action)}</option>{/each}
          </select>
        </label>
        {#if people.length > 0}
          <label class="grid gap-1 text-[13px] font-medium">
            {f.actor}
            <select class={selectClass} bind:value={filter.actor}>
              <option value="">{f.allActors}</option>
              {#each people as person (person.id)}<option value={person.id}>{person.display_name}</option>{/each}
            </select>
          </label>
        {/if}
        {#if outlets.length > 1}
          <label class="grid gap-1 text-[13px] font-medium">
            {f.outlet}
            <select class={selectClass} bind:value={filter.outlet}>
              <option value="">{f.allOutlets}</option>
              {#each outlets as outlet (outlet.id)}<option value={outlet.id}>{outlet.name}</option>{/each}
            </select>
          </label>
        {/if}
        {#if isAuditFiltered(filter, today)}
          <Button size="sm" variant="ghost" onclick={() => (filter = defaultAuditFilter(today))}>{f.reset}</Button>
        {/if}
      </div>
      {#if filterError}<p class="text-[13px] text-destructive-text" role="alert">{filterError}</p>{/if}
    </section>
  {/if}

  {#if list.error && !list.loading}
    {#if forbidden}
      <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
    {:else}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {list.error}
          <Button size="sm" variant="outline" onclick={() => filter && apply(filter)}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
  {/if}

  {#if !list.loaded || (list.loading && list.items.length === 0)}
    <div class="grid gap-2" role="status" aria-label={m.loading}>
      {#each [0, 1, 2, 3, 4] as n (n)}<Skeleton class="h-11 w-full" />{/each}
    </div>
  {:else if list.items.length === 0 && !list.error && !filterError}
    <EmptyState icon={ListChecksIcon} title={filter && isAuditFiltered(filter, today) ? m.emptyFiltered : m.empty} />
  {:else if list.items.length > 0}
    <div class="overflow-x-auto rounded-xl border border-border bg-card">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{m.table.time}</TableHead>
            <TableHead>{m.table.action}</TableHead>
            <TableHead>{m.table.actor}</TableHead>
            <TableHead class="hidden md:table-cell">{m.table.approver}</TableHead>
            <TableHead class="hidden md:table-cell">{m.table.where}</TableHead>
            <TableHead>{m.table.detail}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each list.items as entry (entry.id)}
            <TableRow data-testid="audit-row">
              <TableCell class="num text-[13px] whitespace-nowrap">{dateIn(entry.created_at, tz)} {clockIn(entry.created_at, tz)}</TableCell>
              <TableCell class="text-[13px] font-medium">{actionLabel(entry.action)}</TableCell>
              <TableCell class="text-[13px]">{actorLabel(entry)}</TableCell>
              <TableCell class="hidden text-[13px] md:table-cell">{entry.approver_name ?? messages.common.none}</TableCell>
              <TableCell class="hidden text-[13px] md:table-cell">{whereLabel(entry, outlets.length > 1)}</TableCell>
              <TableCell class="text-[13px]">
                {#if Object.keys(entry.data ?? {}).length > 0}
                  <button
                    type="button"
                    class="text-brand-text hover:underline"
                    aria-expanded={open[entry.id] ?? false}
                    onclick={() => (open = { ...open, [entry.id]: !open[entry.id] })}
                  >{open[entry.id] ? m.hideDetail : m.showDetail}</button>
                  {#if open[entry.id]}
                    <ul class="mt-1 grid max-w-md gap-0.5 font-mono text-xs break-all text-muted-foreground">
                      {#each detailLines(entry.data) as line, i (i)}<li>{line}</li>{/each}
                    </ul>
                  {/if}
                {:else}
                  {messages.common.none}
                {/if}
              </TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    </div>
    {#if list.next}
      <Button variant="outline" class="justify-self-center" disabled={list.loading} onclick={() => list.more()}>{messages.common.loadMore}</Button>
    {/if}
  {/if}
</main>
