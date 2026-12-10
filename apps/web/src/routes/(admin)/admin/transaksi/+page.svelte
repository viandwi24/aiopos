<script lang="ts">
// Transactions (CORE-34, A-08): every sale the server has, newest first, with filters kept in the URL and pages
// read with a cursor. A row opens the detail. Supervisors get only their own shifts (the server narrows).
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ReceiptIcon from "phosphor-svelte/lib/Receipt";
import WarningIcon from "phosphor-svelte/lib/Warning";
import XIcon from "phosphor-svelte/lib/X";
import { onMount, untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { session } from "#lib/api/session.svelte.js";
import type { Device } from "#lib/devices/api.js";
import { dayIn } from "#lib/home/summary.js";
import { OrdersApi } from "#lib/orders/api.js";
import {
  filterFromUrl,
  filterToUrl,
  isFiltered,
  type OrderFilter,
  type OrderSummary,
  orderProblemText,
  SEARCH_KINDS,
  STATUSES,
  statusTone,
  toQuery,
} from "#lib/orders/filters.js";
import { businessStore } from "#lib/shell/instance.js";
import { type Person, toPerson } from "#lib/staff/api.js";
import { clockIn, dateIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { replaceState } from "$app/navigation";
import { page } from "$app/state";

const m = messages.orders;
const f = m.filters;
const api = new OrdersApi(makeApiClient(), () => session.businessId);
const list = new CursorList<OrderSummary>(orderProblemText);

let filter = $state<OrderFilter | null>(null);
let filterError = $state<string | null>(null);
let showFilters = $state(false);
let devices = $state<Device[]>([]);
let people = $state<Person[]>([]);

const tz = $derived(businessStore.timezone);
const today = $derived(dayIn(tz));
const outlets = $derived(businessStore.outlets);
const shownDevices = $derived(
  filter?.outlet ? devices.filter((d) => d.outlet_id === filter?.outlet) : devices,
);

onMount(() => {
  void api.devices().then((r) => {
    if (r.ok) devices = r.data.items ?? [];
  });
  void api.staff().then((r) => {
    if (r.ok) people = (r.data.items ?? []).flatMap((raw) => toPerson(raw) ?? []);
  });
});

// The filter is read from the URL once the business zone is known, since "the last seven days" depends on it.
$effect(() => {
  if (!businessStore.ready || filter !== null) return;
  filter = filterFromUrl(page.url.searchParams, today);
});

$effect(() => {
  if (!filter) return;
  const current = { ...filter };
  const wait = current.search.trim() ? 300 : 0;
  const timer = setTimeout(() => untrack(() => apply(current)), wait);
  return () => clearTimeout(timer);
});

function apply(current: OrderFilter) {
  const query = toQuery(current);
  const url = `/admin/transaksi${filterToUrl(current, today)}`;
  if (`${page.url.pathname}${page.url.search}` !== url) void replaceState(url, {});
  if (!query.ok) {
    filterError = query.error;
    list.clear();
    return;
  }
  filterError = null;
  void list.refresh((cursor) =>
    api
      .list(query.query, cursor)
      .then((r) => (r.ok ? { ...r, data: { items: r.data.items, next_cursor: r.data.next_cursor } } : r)),
  );
}

function reset() {
  filter = filterFromUrl(new URLSearchParams(), today);
}

function deviceLabel(order: OrderSummary): string {
  return outlets.length > 1 ? `${order.outlet_name} · ${order.device_code}` : order.device_code;
}

const forbidden = $derived(list.problem?.status === 403 && list.problem.code !== "outlet_out_of_scope");
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />

  {#if filter}
    <div class="md:hidden">
      <Button variant="outline" size="sm" aria-expanded={showFilters} onclick={() => (showFilters = !showFilters)} data-testid="filter-toggle">
        {f.toggle}{isFiltered(filter, today) ? ` · ${f.active}` : ""}
      </Button>
    </div>
    <section aria-label={f.label} class="grid gap-3 rounded-xl border border-border bg-card p-3 {showFilters ? '' : 'max-md:hidden'}">
      <div class="flex flex-wrap items-end gap-3">
        <label class="grid gap-1 text-[13px] font-medium">
          {f.from}
          <input type="date" class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" max={filter.to || undefined} bind:value={filter.from} data-testid="filter-from" />
        </label>
        <label class="grid gap-1 text-[13px] font-medium">
          {f.to}
          <input type="date" class="h-9 rounded-md border border-input bg-card px-2.5 font-mono text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" min={filter.from || undefined} bind:value={filter.to} data-testid="filter-to" />
        </label>
        {#if outlets.length > 1}
          <label class="grid gap-1 text-[13px] font-medium">
            {f.outlet}
            <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" bind:value={filter.outlet}>
              <option value="">{f.allOutlets}</option>
              {#each outlets as outlet (outlet.id)}<option value={outlet.id}>{outlet.name}</option>{/each}
            </select>
          </label>
        {/if}
        {#if shownDevices.length > 0}
          <label class="grid gap-1 text-[13px] font-medium">
            {f.device}
            <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" bind:value={filter.device}>
              <option value="">{f.allDevices}</option>
              {#each shownDevices as device (device.id)}<option value={device.id}>{device.code} · {device.name}</option>{/each}
            </select>
          </label>
        {/if}
        {#if people.length > 0}
          <label class="grid gap-1 text-[13px] font-medium">
            {f.cashier}
            <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" bind:value={filter.cashier}>
              <option value="">{f.allCashiers}</option>
              {#each people as person (person.id)}<option value={person.id}>{person.display_name}</option>{/each}
            </select>
          </label>
        {/if}
        <label class="grid gap-1 text-[13px] font-medium">
          {f.status}
          <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" bind:value={filter.status} data-testid="filter-status">
            <option value="">{f.allStatuses}</option>
            {#each STATUSES as status (status)}<option value={status}>{m.status[status]}</option>{/each}
          </select>
        </label>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <select class="h-9 rounded-md border border-input bg-card px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:shadow-ring" aria-label={f.searchBy} bind:value={filter.searchKind}>
          {#each SEARCH_KINDS as kind (kind)}<option value={kind}>{f.searchKinds[kind]}</option>{/each}
        </select>
        <Input
          type="search"
          class="max-w-xs bg-muted {filter.searchKind === 'customer' ? '' : 'font-mono'}"
          inputmode={filter.searchKind === "total" ? "numeric" : "text"}
          placeholder={f.placeholder[filter.searchKind]}
          aria-label={`${f.search}: ${f.searchKinds[filter.searchKind]}`}
          autocomplete="off"
          bind:value={filter.search}
          data-testid="filter-search"
        />
        {#if filter.shift}
          <Badge variant="brand" class="h-8 gap-1 ps-2.5 pe-1">
            {f.shiftChip}
            <button type="button" class="grid size-5 place-items-center rounded hover:bg-brand-soft-border" aria-label={f.clearShift} onclick={() => filter && (filter.shift = "")}>
              <XIcon class="size-3" aria-hidden="true" />
            </button>
          </Badge>
        {/if}
        {#if filter.customerId}
          <Badge variant="brand" class="h-8 gap-1 ps-2.5 pe-1" data-testid="filter-customer">
            {f.customerChip}
            <button type="button" class="grid size-5 place-items-center rounded hover:bg-brand-soft-border" aria-label={f.clearCustomer} onclick={() => filter && (filter.customerId = "")}>
              <XIcon class="size-3" aria-hidden="true" />
            </button>
          </Badge>
        {/if}
        {#if isFiltered(filter, today)}
          <Button size="sm" variant="ghost" onclick={reset}>{f.reset}</Button>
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
    <EmptyState icon={ReceiptIcon} title={filter && isFiltered(filter, today) ? m.emptyFiltered : m.empty} />
  {:else if list.items.length > 0}
    <!-- Laptop: a table. Phone: one line per sale (DESIGN 3.7). -->
    <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{m.table.number}</TableHead>
            <TableHead>{m.table.time}</TableHead>
            <TableHead>{m.table.outlet}</TableHead>
            <TableHead>{m.table.customer}</TableHead>
            <TableHead>{m.table.by}</TableHead>
            <TableHead class="text-end">{m.table.items}</TableHead>
            <TableHead class="text-end">{m.table.total}</TableHead>
            <TableHead>{m.table.status}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each list.items as order (order.id)}
            <TableRow data-testid="order-row">
              <TableCell class="font-mono text-[13px]">
                <a href={`/admin/transaksi/${order.id}`} class="font-medium text-brand-text hover:underline">{order.number}</a>
              </TableCell>
              <TableCell class="num text-[13px]">{dateIn(order.created_at, tz)} {clockIn(order.created_at, tz)}</TableCell>
              <TableCell class="text-[13px]">{deviceLabel(order)}</TableCell>
              <TableCell class="text-[13px]">{order.customer_name ?? order.label ?? "–"}</TableCell>
              <TableCell class="text-[13px]">{order.created_by.name}</TableCell>
              <TableCell numeric>{order.line_count}</TableCell>
              <TableCell numeric>
                <span class="inline-flex items-center gap-1">
                  {#if order.total_mismatch}<WarningIcon class="size-3.5 text-warning-text" aria-label={m.table.mismatch} />{/if}
                  {formatIDR(order.total)}
                </span>
              </TableCell>
              <TableCell><Badge variant={statusTone(order.status)}>{m.status[order.status]}</Badge></TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    </div>
    <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
      {#each list.items as order (order.id)}
        <li>
          <a href={`/admin/transaksi/${order.id}`} class="flex items-center justify-between gap-3 px-3.5 py-3">
            <span class="grid min-w-0 gap-0.5">
              <span class="font-mono text-[13px] font-medium">{order.number}</span>
              <span class="truncate text-xs text-muted-foreground">{clockIn(order.created_at, tz)} · {dateIn(order.created_at, tz)} · {order.created_by.name}</span>
            </span>
            <span class="grid justify-items-end gap-1">
              <span class="num text-[14px] font-medium">{formatIDR(order.total)}</span>
              <Badge variant={statusTone(order.status)}>{m.status[order.status]}</Badge>
            </span>
          </a>
        </li>
      {/each}
    </ul>
    {#if list.next}
      <Button variant="outline" class="justify-self-center" disabled={list.loading} onclick={() => list.more()}>{messages.common.loadMore}</Button>
    {/if}
  {/if}
</main>
