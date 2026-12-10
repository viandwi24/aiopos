<script lang="ts">
// Customers (A-09, CORE-30): search by name or phone, filter on open kasbon and phone conflicts, add a customer.
// A row opens the detail. Filters live in the URL so a link (or the back button) shows the same list.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import DownloadSimpleIcon from "phosphor-svelte/lib/DownloadSimple";
import PlusIcon from "phosphor-svelte/lib/Plus";
import UploadSimpleIcon from "phosphor-svelte/lib/UploadSimple";
import UsersIcon from "phosphor-svelte/lib/Users";
import { untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { CursorList } from "#lib/api/cursor-list.svelte.js";
import { session } from "#lib/api/session.svelte.js";
import { type Customer, CustomersApi } from "#lib/customers/api.js";
import CustomerSheet from "#lib/customers/customer-sheet.svelte";
import { CustomerImportApi, importProblemText, saveBlob } from "#lib/customers/import.js";
import {
  type CustomerFilter,
  canManage,
  canSetLimit,
  customerFilterFromUrl,
  customerFilterToUrl,
  customerProblemText,
  customersQuery,
  dayText,
  defaultCustomerFilter,
  isCustomerFiltered,
  phoneText,
} from "#lib/customers/rules.js";
import SectionTabs from "#lib/customers/section-tabs.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { goto, replaceState } from "$app/navigation";
import { page } from "$app/state";

const m = messages.customers;
const f = m.filters;
const api = new CustomersApi(makeApiClient(), () => session.businessId);
const list = new CursorList<Customer>(customerProblemText);
const transfer = new CustomerImportApi(makeApiClient(), () => session.businessId);

let filter = $state<CustomerFilter>(customerFilterFromUrl(page.url.searchParams));
let sheetOpen = $state(false);
let exporting = $state(false);
let exportError = $state<string | null>(null);

const member = $derived(session.business);
const forbidden = $derived(list.problem?.status === 403);

$effect(() => {
  const current = { ...filter };
  void session.businessId;
  const wait = current.q.trim() ? 300 : 0;
  const timer = setTimeout(() => untrack(() => apply(current)), wait);
  return () => clearTimeout(timer);
});

function apply(current: CustomerFilter) {
  const url = `/admin/pelanggan${customerFilterToUrl(current)}`;
  if (`${page.url.pathname}${page.url.search}` !== url) void replaceState(url, {});
  const query = customersQuery(current);
  void list.refresh((cursor) =>
    api
      .list(query, cursor)
      .then((r) => (r.ok ? { ...r, data: { items: r.data.items, next_cursor: r.data.next_cursor } } : r)),
  );
}

// The customers as an Excel file: the same columns as the import template, so the file can be edited and imported back.
async function exportFile() {
  exporting = true;
  exportError = null;
  const answer = await transfer.export("xlsx", filter.archived);
  exporting = false;
  if (!answer.ok) {
    exportError = `${messages.customerImport.exportFailed} ${importProblemText(answer.problem)}`;
    return;
  }
  saveBlob(answer.data, "pelanggan.xlsx");
}

function saved(c: Customer) {
  void goto(`/admin/pelanggan/${c.id}`);
}

const checkClass = "size-4 accent-[var(--color-brand)]";
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canManage(member)}
        <Button variant="outline" href="/admin/pelanggan/impor" data-testid="customer-import">
          <UploadSimpleIcon class="size-4" aria-hidden="true" />{messages.customerImport.open}
        </Button>
        <Button variant="outline" disabled={exporting} onclick={exportFile} data-testid="customer-export">
          <DownloadSimpleIcon class="size-4" aria-hidden="true" />{exporting ? messages.customerImport.exporting : messages.customerImport.export}
        </Button>
        <Button onclick={() => (sheetOpen = true)} data-testid="customer-add">
          <PlusIcon class="size-4" aria-hidden="true" />{m.add}
        </Button>
      {/if}
    {/snippet}
  </PageHeader>

  <SectionTabs current="customers" />

  {#if exportError}
    <Alert variant="destructive" role="alert"><AlertDescription>{exportError}</AlertDescription></Alert>
  {/if}

  <section aria-label={f.label} class="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-xl border border-border bg-card p-3">
    <Input
      type="search"
      class="w-full bg-muted sm:max-w-xs"
      placeholder={f.placeholder}
      aria-label={f.search}
      autocomplete="off"
      maxlength={80}
      bind:value={filter.q}
      data-testid="customer-search"
    />
    <label class="flex items-center gap-2 text-[14px]">
      <input type="checkbox" class={checkClass} bind:checked={filter.withDebt} data-testid="filter-debt" />{f.withDebt}
    </label>
    <label class="flex items-center gap-2 text-[14px]">
      <input type="checkbox" class={checkClass} bind:checked={filter.conflicts} data-testid="filter-conflicts" />{f.conflicts}
    </label>
    <label class="flex items-center gap-2 text-[14px]">
      <input type="checkbox" class={checkClass} bind:checked={filter.archived} />{f.archived}
    </label>
    {#if isCustomerFiltered(filter)}
      <Button size="sm" variant="ghost" onclick={() => (filter = defaultCustomerFilter())}>{f.reset}</Button>
    {/if}
  </section>

  {#if list.error && !list.loading}
    {#if forbidden}
      <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
    {:else}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {list.error}
          <Button size="sm" variant="outline" onclick={() => apply(filter)}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
  {/if}

  {#if !list.loaded || (list.loading && list.items.length === 0)}
    <div class="grid gap-2" role="status" aria-label={m.loading}>
      {#each [0, 1, 2, 3, 4] as n (n)}<Skeleton class="h-11 w-full" />{/each}
    </div>
  {:else if list.items.length === 0 && !list.error}
    {#if isCustomerFiltered(filter)}
      <EmptyState icon={UsersIcon} title={m.emptyFiltered} description={m.emptyFilteredLead} testid="customers-empty" />
    {:else}
      <EmptyState icon={UsersIcon} title={m.empty} description={m.emptyLead} testid="customers-empty">
        {#snippet action()}
          {#if canManage(member)}
            <Button onclick={() => (sheetOpen = true)}><PlusIcon class="size-4" aria-hidden="true" />{m.add}</Button>
          {/if}
        {/snippet}
      </EmptyState>
    {/if}
  {:else if list.items.length > 0}
    <!-- Laptop: a table. Phone: one line per customer (DESIGN 3.7). -->
    <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{m.table.name}</TableHead>
            <TableHead>{m.table.phone}</TableHead>
            <TableHead class="text-end">{m.table.outstanding}</TableHead>
            <TableHead>{m.table.nextDue}</TableHead>
            <TableHead class="text-end">{m.table.limit}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each list.items as c (c.id)}
            <TableRow data-testid="customer-row">
              <TableCell>
                <span class="inline-flex flex-wrap items-center gap-2">
                  <a href={`/admin/pelanggan/${c.id}`} class="font-medium text-brand-text hover:underline">{c.name}</a>
                  {#if c.phone_conflict}<Badge variant="warning">{m.conflictBadge}</Badge>{/if}
                  {#if c.archived_at}<Badge variant="secondary">{m.archivedBadge}</Badge>{/if}
                </span>
              </TableCell>
              <TableCell class="font-mono text-[13px]">{c.phone ? phoneText(c.phone) : m.noPhone}</TableCell>
              <TableCell numeric>{c.outstanding > 0 ? formatIDR(c.outstanding) : messages.common.none}</TableCell>
              <TableCell class="num text-[13px]">{c.next_due_date ? dayText(c.next_due_date) : messages.common.none}</TableCell>
              <TableCell numeric>{c.receivable_limit === null ? m.noLimit : formatIDR(c.receivable_limit)}</TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    </div>
    <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
      {#each list.items as c (c.id)}
        <li>
          <a href={`/admin/pelanggan/${c.id}`} class="flex items-center justify-between gap-3 px-3.5 py-3">
            <span class="grid min-w-0 gap-0.5">
              <span class="truncate text-[14px] font-medium">{c.name}</span>
              <span class="truncate font-mono text-xs text-muted-foreground">{c.phone ? phoneText(c.phone) : m.noPhone}</span>
            </span>
            <span class="grid justify-items-end gap-1">
              {#if c.outstanding > 0}<span class="num text-[14px] font-medium">{formatIDR(c.outstanding)}</span>{/if}
              {#if c.phone_conflict}<Badge variant="warning">{m.conflictBadge}</Badge>{/if}
              {#if c.archived_at}<Badge variant="secondary">{m.archivedBadge}</Badge>{/if}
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

<CustomerSheet bind:open={sheetOpen} customer={null} {api} mayLimit={canSetLimit(member)} onsaved={saved} />
