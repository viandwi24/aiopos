<script lang="ts">
// Stock counts (opname, CORE-29, flow F12): the list, newest first, and starting a count at one outlet. An outlet
// holds at most one draft; its "Lanjutkan" replaces "Mulai". Everything here needs `stock.adjust`.
import { Field } from "@pos/ui";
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
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ClipboardTextIcon from "phosphor-svelte/lib/ClipboardText";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { refusalKept } from "#lib/api/result.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { businessStore } from "#lib/shell/instance.js";
import { type CountStatus, StockApi, type StockCount } from "#lib/stock/api.js";
import { draftOf } from "#lib/stock/count.js";
import { stockProblemText } from "#lib/stock/movements.js";
import SectionNav from "#lib/stock/section-nav.svelte";
import { dateTimeIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Select from "#lib/ui/select.svelte";
import { goto, replaceState } from "$app/navigation";
import { page } from "$app/state";

const m = messages.stock;
const c = m.counts;
const api = new StockApi(makeApiClient(), () => session.businessId);
const list = new CursorList<StockCount>(stockProblemText);

let drafts = $state<StockCount[]>([]);
let startOpen = $state(false);
let startOutlet = $state("");
let startNote = $state("");
let startId = $state(uuidv7());
let starting = $state(false);
let startError = $state<string | null>(null);

const tz = $derived(businessStore.timezone);
const outlets = $derived(businessStore.outlets);
const multiOutlet = $derived(outlets.length > 1);
const forbidden = $derived(list.problem?.status === 403 && list.problem.code !== "outlet_out_of_scope");
const chosenDraft = $derived(startOutlet ? draftOf(drafts, startOutlet) : null);

const tone: Record<CountStatus, "warning" | "success" | "secondary"> = {
  draft: "warning",
  completed: "success",
  cancelled: "secondary",
};

onMount(() => {
  load();
});

// "Mulai opname" on the Stok tab links here with ?mulai=1: open the start dialog as soon as the outlets are known.
let autoStarted = false;
$effect(() => {
  if (autoStarted || !businessStore.ready || page.url.searchParams.get("mulai") !== "1") return;
  autoStarted = true;
  openStart();
  replaceState("/admin/stok/opname", {});
});

function load() {
  void list.refresh((cursor) =>
    api
      .counts({}, cursor)
      .then((r) => (r.ok ? { ...r, data: { items: r.data.items, next_cursor: r.data.next_cursor } } : r)),
  );
  void api.counts({ status: "draft", limit: 200 }, null).then((r) => {
    if (r.ok) drafts = r.data.items;
  });
}

function openStart() {
  startOutlet = outlets.length === 1 ? (outlets[0]?.id ?? "") : startOutlet || (outlets[0]?.id ?? "");
  startNote = "";
  startError = null;
  startId = uuidv7();
  startOpen = true;
}

async function start() {
  if (!startOutlet || starting) return;
  if (chosenDraft) {
    void goto(`/admin/stok/opname/${chosenDraft.id}`);
    return;
  }
  starting = true;
  startError = null;
  const note = startNote.trim();
  const result = await api.startCount({ id: startId, outlet_id: startOutlet, ...(note ? { note } : {}) });
  starting = false;
  if (result.ok) {
    startOpen = false;
    void goto(`/admin/stok/opname/${result.data.id}`);
    return;
  }
  if (result.problem.code === "count_in_progress") {
    // Someone else started one meanwhile: open theirs instead of a second.
    const again = await api.counts({ status: "draft", outlet_id: startOutlet, limit: 1 }, null);
    const draft = again.ok ? again.data.items[0] : undefined;
    if (draft) {
      startOpen = false;
      void goto(`/admin/stok/opname/${draft.id}`);
      return;
    }
  }
  startError = stockProblemText(result.problem);
  if (refusalKept(result.problem)) startId = uuidv7();
}
</script>

<svelte:head>
  <title>{c.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={c.lead}>
    {#snippet actions()}
      {#if !forbidden && list.items.length > 0 && outlets.length > 0}
        <Button onclick={openStart} data-testid="count-start">{c.start}</Button>
      {/if}
    {/snippet}
  </PageHeader>

  <SectionNav current="counts" />

  {#if forbidden}
    <Alert><AlertDescription>{m.readOnly}</AlertDescription></Alert>
  {:else}
    {#each drafts as draft (draft.id)}
      <Alert variant="warning" data-testid="count-draft-banner">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {fill(c.draftBanner, { outlet: draft.outlet_name, time: dateTimeIn(draft.started_at, tz) })}
          <Button size="sm" href={`/admin/stok/opname/${draft.id}`}>{c.resume}</Button>
        </AlertDescription>
      </Alert>
    {/each}

    {#if list.error && !list.loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {list.error}
          <Button size="sm" variant="outline" onclick={load}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}

    {#if !list.loaded || (list.loading && list.items.length === 0)}
      <div class="grid gap-2" role="status" aria-label={c.loading}>
        {#each [0, 1, 2] as n (n)}<Skeleton class="h-11 w-full" />{/each}
      </div>
    {:else if list.items.length === 0 && !list.error}
      <EmptyState icon={ClipboardTextIcon} title={c.empty} description={c.emptyLead} testid="counts-empty">
        {#snippet action()}
          {#if outlets.length > 0}<Button onclick={openStart}>{c.start}</Button>{/if}
        {/snippet}
      </EmptyState>
    {:else if list.items.length > 0}
      <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{c.table.started}</TableHead>
              {#if multiOutlet}<TableHead>{c.table.outlet}</TableHead>{/if}
              <TableHead>{c.table.by}</TableHead>
              <TableHead class="text-end">{c.table.lines}</TableHead>
              <TableHead>{c.table.status}</TableHead>
              <TableHead>{c.table.closed}</TableHead>
              <TableHead class="text-end"><span class="sr-only">{c.view}</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each list.items as count (count.id)}
              <TableRow data-testid="count-row">
                <TableCell class="num text-[13px]">{dateTimeIn(count.started_at, tz)}</TableCell>
                {#if multiOutlet}<TableCell class="text-[13px]">{count.outlet_name}</TableCell>{/if}
                <TableCell class="text-[13px]">{count.created_by_name}</TableCell>
                <TableCell numeric>{count.line_count}</TableCell>
                <TableCell><Badge variant={tone[count.status]}>{c.status[count.status]}</Badge></TableCell>
                <TableCell class="num text-[13px] text-foreground-2">{count.closed_at ? dateTimeIn(count.closed_at, tz) : "–"}</TableCell>
                <TableCell class="text-end">
                  <Button size="sm" variant={count.status === "draft" ? "default" : "ghost"} href={`/admin/stok/opname/${count.id}`}>
                    {count.status === "draft" ? c.resume : c.view}
                  </Button>
                </TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
      <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
        {#each list.items as count (count.id)}
          <li>
            <a href={`/admin/stok/opname/${count.id}`} class="flex items-center justify-between gap-3 px-3.5 py-3">
              <span class="grid min-w-0 gap-0.5">
                <span class="num text-[13px] font-medium">{dateTimeIn(count.started_at, tz)}</span>
                <span class="truncate text-xs text-muted-foreground">
                  {#if multiOutlet}{count.outlet_name} · {/if}{count.created_by_name} · {count.line_count}
                </span>
              </span>
              <Badge variant={tone[count.status]}>{c.status[count.status]}</Badge>
            </a>
          </li>
        {/each}
      </ul>
      {#if list.next}
        <Button variant="outline" class="justify-self-center" disabled={list.loading} onclick={() => list.more()}>{messages.common.loadMore}</Button>
      {/if}
    {/if}
  {/if}
</main>

<Dialog bind:open={startOpen}>
  <DialogContent>
    <DialogHeader>
      <DialogTitle>{c.startTitle}</DialogTitle>
      <DialogDescription>{c.startDescription}</DialogDescription>
    </DialogHeader>
    <form
      class="grid gap-4"
      onsubmit={(e) => {
        e.preventDefault();
        void start();
      }}
      novalidate
    >
      {#if startError}
        <Alert variant="destructive" role="alert"><AlertDescription>{startError}</AlertDescription></Alert>
      {/if}
      {#if multiOutlet}
        <Select label={m.outlet} bind:value={startOutlet} data-testid="count-start-outlet">
          {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
        </Select>
      {/if}
      {#if chosenDraft}
        <p class="text-[13px] text-warning-text">{c.errors.count_in_progress}</p>
      {:else}
        <Field label={c.note} placeholder={c.notePlaceholder} maxlength={200} autocomplete="off" bind:value={startNote} />
      {/if}
      <DialogFooter>
        <Button type="button" variant="outline" onclick={() => (startOpen = false)}>{messages.common.cancel}</Button>
        <Button type="submit" disabled={starting || !startOutlet} data-testid="count-start-confirm">
          {chosenDraft ? c.resume : starting ? c.starting : c.start}
        </Button>
      </DialogFooter>
    </form>
  </DialogContent>
</Dialog>
