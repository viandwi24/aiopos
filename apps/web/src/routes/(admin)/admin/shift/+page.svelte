<script lang="ts">
// Shifts and cash (US-093, CORE-27): every shift, newest first, with opening cash, counted cash and the
// variance. Expected cash and variance come from the server only for `shift.view_expected`; otherwise hidden.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import CashRegisterIcon from "phosphor-svelte/lib/CashRegister";
import { onMount, untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { session } from "#lib/api/session.svelte.js";
import type { Device } from "#lib/devices/api.js";
import { dayIn } from "#lib/home/summary.js";
import { businessStore } from "#lib/shell/instance.js";
import { ShiftsApi } from "#lib/shifts/api.js";
import {
  SHIFT_STATUSES,
  type ShiftFilter,
  type ShiftSummary,
  shiftFilterFromUrl,
  shiftFilterToUrl,
  shiftProblemText,
  shiftQuery,
  statusVariant,
  varianceView,
} from "#lib/shifts/summary.js";
import { clockIn, dateIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { replaceState } from "$app/navigation";
import { page } from "$app/state";

const m = messages.shifts;
const f = m.filters;
const api = new ShiftsApi(makeApiClient(), () => session.businessId);
const list = new CursorList<ShiftSummary>(shiftProblemText);

let filter = $state<ShiftFilter | null>(null);
let filterError = $state<string | null>(null);
let devices = $state<Device[]>([]);

const tz = $derived(businessStore.timezone);
const today = $derived(dayIn(tz));
const outlets = $derived(businessStore.outlets);
const shownDevices = $derived(
  filter?.outlet ? devices.filter((d) => d.outlet_id === filter?.outlet) : devices,
);
// When no row carries an expected figure, the account cannot see them: the columns are not drawn at all.
const expectedShown = $derived(list.items.some((s) => s.expected_cash != null || s.variance != null));

onMount(() => {
  void api.devices().then((r) => {
    if (r.ok) devices = r.data.items ?? [];
  });
});

$effect(() => {
  if (!businessStore.ready || filter !== null) return;
  filter = shiftFilterFromUrl(page.url.searchParams, today);
});

$effect(() => {
  if (!filter) return;
  const current = { ...filter };
  untrack(() => apply(current));
});

function apply(current: ShiftFilter) {
  const url = `/admin/shift${shiftFilterToUrl(current, today)}`;
  if (`${page.url.pathname}${page.url.search}` !== url) void replaceState(url, {});
  const q = shiftQuery(current);
  if (!q.ok) {
    filterError = q.error;
    list.clear();
    return;
  }
  filterError = null;
  void list.refresh((cursor) =>
    api
      .list(q.query, cursor)
      .then((r) => (r.ok ? { ...r, data: { items: r.data.items, next_cursor: r.data.next_cursor } } : r)),
  );
}

const toneClass = {
  success: "text-success-text",
  warning: "text-warning-text",
  destructive: "text-destructive-text",
  hidden: "",
};
const selectClass =
  "h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring";
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />

  {#if filter}
    <section aria-label={f.label} class="flex flex-wrap items-end gap-3 rounded-xl border border-border bg-card p-3">
      <label class="grid gap-1 text-[13px] font-medium">
        {f.from}
        <input type="date" class="{selectClass} font-mono" max={filter.to || undefined} bind:value={filter.from} />
      </label>
      <label class="grid gap-1 text-[13px] font-medium">
        {f.to}
        <input type="date" class="{selectClass} font-mono" min={filter.from || undefined} bind:value={filter.to} />
      </label>
      {#if outlets.length > 1}
        <label class="grid gap-1 text-[13px] font-medium">
          {f.outlet}
          <select class={selectClass} bind:value={filter.outlet}>
            <option value="">{f.allOutlets}</option>
            {#each outlets as outlet (outlet.id)}<option value={outlet.id}>{outlet.name}</option>{/each}
          </select>
        </label>
      {/if}
      {#if shownDevices.length > 0}
        <label class="grid gap-1 text-[13px] font-medium">
          {f.device}
          <select class={selectClass} bind:value={filter.device}>
            <option value="">{f.allDevices}</option>
            {#each shownDevices as device (device.id)}<option value={device.id}>{device.code} · {device.name}</option>{/each}
          </select>
        </label>
      {/if}
      <label class="grid gap-1 text-[13px] font-medium">
        {f.status}
        <select class={selectClass} bind:value={filter.status} data-testid="shift-status">
          <option value="">{f.allStatuses}</option>
          {#each SHIFT_STATUSES as status (status)}<option value={status}>{m.status[status]}</option>{/each}
        </select>
      </label>
      {#if shiftFilterToUrl(filter, today)}
        <Button size="sm" variant="ghost" onclick={() => (filter = shiftFilterFromUrl(new URLSearchParams(), today))}>{f.reset}</Button>
      {/if}
      {#if filterError}<p class="basis-full text-[13px] text-destructive-text" role="alert">{filterError}</p>{/if}
    </section>
  {/if}

  {#if list.error && !list.loading}
    <Alert variant={list.problem?.status === 403 ? "default" : "destructive"} role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {list.error}
        {#if list.problem?.status !== 403}<Button size="sm" variant="outline" onclick={() => filter && apply(filter)}>{messages.common.retry}</Button>{/if}
      </AlertDescription>
    </Alert>
  {/if}

  {#if !list.loaded || (list.loading && list.items.length === 0)}
    <div class="grid gap-2" role="status" aria-label={m.loading}>
      {#each [0, 1, 2, 3] as n (n)}<Skeleton class="h-11 w-full" />{/each}
    </div>
  {:else if list.items.length === 0 && !list.error && !filterError}
    <EmptyState icon={CashRegisterIcon} title={filter && shiftFilterToUrl(filter, today) ? m.emptyFiltered : m.empty} />
  {:else if list.items.length > 0}
    <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{m.table.opened}</TableHead>
            <TableHead>{m.table.device}</TableHead>
            <TableHead>{m.table.by}</TableHead>
            <TableHead class="text-end">{m.table.opening}</TableHead>
            {#if expectedShown}<TableHead class="text-end">{m.table.expected}</TableHead>{/if}
            <TableHead class="text-end">{m.table.counted}</TableHead>
            {#if expectedShown}<TableHead class="text-end">{m.table.variance}</TableHead>{/if}
            <TableHead>{m.table.status}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each list.items as shift (shift.id)}
            {@const v = varianceView(shift.variance)}
            <TableRow data-testid="shift-row">
              <TableCell class="num text-[13px]">
                <a class="font-medium text-brand-text hover:underline" href={`/admin/shift/${shift.id}`}>{dateIn(shift.opened_at, tz)} {clockIn(shift.opened_at, tz)}</a>
              </TableCell>
              <TableCell class="text-[13px]">{outlets.length > 1 ? `${shift.outlet_name} · ` : ""}{shift.device_code} · {shift.device_name}</TableCell>
              <TableCell class="text-[13px]">{shift.opened_by.name}{#if shift.closed_by && shift.closed_by.id !== shift.opened_by.id} → {shift.closed_by.name}{/if}</TableCell>
              <TableCell numeric>{formatIDR(shift.opening_cash)}</TableCell>
              {#if expectedShown}<TableCell numeric>{shift.expected_cash != null ? formatIDR(shift.expected_cash) : "–"}</TableCell>{/if}
              <TableCell numeric>{shift.counted_cash != null ? formatIDR(shift.counted_cash) : "–"}</TableCell>
              {#if expectedShown}
                <TableCell numeric>
                  {#if v.tone !== "hidden"}<span class="font-medium {toneClass[v.tone]}">{v.amount}</span> <span class="text-xs {toneClass[v.tone]}">{v.label}</span>{:else}–{/if}
                </TableCell>
              {/if}
              <TableCell><Badge variant={statusVariant(shift.status)}>{m.status[shift.status]}</Badge></TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    </div>
    <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
      {#each list.items as shift (shift.id)}
        {@const v = varianceView(shift.variance)}
        <li>
          <a href={`/admin/shift/${shift.id}`} class="flex items-center justify-between gap-3 px-3.5 py-3">
            <span class="grid min-w-0 gap-0.5">
              <span class="text-[14px] font-medium">{shift.device_code} · {shift.opened_by.name}</span>
              <span class="num text-xs text-muted-foreground">{dateIn(shift.opened_at, tz)} {clockIn(shift.opened_at, tz)}</span>
            </span>
            <span class="grid justify-items-end gap-1">
              {#if v.tone !== "hidden"}<span class="num text-[14px] font-medium {toneClass[v.tone]}">{v.amount}</span>{/if}
              <Badge variant={statusVariant(shift.status)}>{m.status[shift.status]}</Badge>
            </span>
          </a>
        </li>
      {/each}
    </ul>
    {#if !expectedShown && list.items.some((s) => s.status === "closed")}<p class="text-[13px] text-muted-foreground">{m.variance.hidden}</p>{/if}
    {#if list.next}
      <Button variant="outline" class="justify-self-center" disabled={list.loading} onclick={() => list.more()}>{messages.common.loadMore}</Button>
    {/if}
  {/if}
</main>
