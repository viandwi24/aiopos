<script lang="ts">
// Pembelian (MOD-07): purchase orders, newest first, filtered by status. A new draft needs at least one supplier.
import { formatIDR, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ShoppingCartIcon from "phosphor-svelte/lib/ShoppingCart";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import {
  type Order,
  type OrderStatus,
  PurchasingApi,
  purchasingProblemText,
  type Supplier,
} from "#lib/purchasing/api.js";
import { orderTone } from "#lib/purchasing/format.js";
import OrderForm from "#lib/purchasing/order-form.svelte";
import SectionNav from "#lib/purchasing/section-nav.svelte";
import { businessStore } from "#lib/shell/instance.js";
import { dateIn } from "#lib/time.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { goto } from "$app/navigation";

const m = messages.purchasing;
const t = m.orders;
const PAGE = 50;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);

let items = $state<Order[]>([]);
let suppliers = $state<Supplier[]>([]);
let status = $state<OrderStatus | "all">("all");
let more = $state(false);
let loading = $state(true);
let loaded = $state(false);
let problem = $state<ApiProblem | null>(null);
let formOpen = $state(false);
let run = 0;

const tz = $derived(businessStore.timezone);
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403 && problem.code !== "outlet_out_of_scope");
const canCreate = $derived(suppliers.some((s) => !s.archived));
const options = [
  { value: "all" as const, label: t.filterAll },
  ...(["draft", "ordered", "partial", "received", "closed", "cancelled"] as const).map((v) => ({
    value: v,
    label: m.status[v],
  })),
];

onMount(() => {
  void load(false);
  void api.suppliers().then((r) => {
    if (r.ok) suppliers = r.data.items;
  });
});

async function load(append: boolean) {
  const mine = ++run;
  loading = true;
  const r = await api.orders({
    ...(status === "all" ? {} : { status }),
    offset: append ? items.length : 0,
    limit: PAGE,
  });
  if (mine !== run) return;
  loading = false;
  loaded = true;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  items = append ? [...items, ...r.data.items] : r.data.items;
  more = r.data.items.length === PAGE;
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if canCreate && items.length > 0}<Button onclick={() => (formOpen = true)} data-testid="order-create">{t.create}</Button>{/if}
    {/snippet}
  </PageHeader>
  <SectionNav current="orders" />

  {#if notActive}
    <Alert><AlertDescription class="flex flex-wrap items-center justify-between gap-3">{m.notActive}<Button size="sm" variant="outline" href="/admin/modul">{m.toModules}</Button></AlertDescription></Alert>
  {:else if forbidden}
    <Alert><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else}
    {#if problem && !loading}
      <Alert variant="destructive" role="alert">
        <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
          {purchasingProblemText(problem)}
          <Button size="sm" variant="outline" onclick={() => load(false)}>{messages.common.retry}</Button>
        </AlertDescription>
      </Alert>
    {/if}
    <SegmentedControl size="compact" label={t.filterAll} {options} value={status} onchange={(v: OrderStatus | "all") => { status = v; void load(false); }} testid="order-filter" />

    {#if !loaded || (loading && items.length === 0)}
      <div class="grid gap-2" role="status" aria-label={t.loading}>{#each [0, 1, 2] as n (n)}<Skeleton class="h-11 w-full" />{/each}</div>
    {:else if items.length === 0 && !problem}
      {#if status === "all"}
        <EmptyState icon={ShoppingCartIcon} title={t.empty} description={canCreate ? t.emptyLead : t.emptyNoSupplier} testid="orders-empty">
          {#snippet action()}
            {#if canCreate}<Button onclick={() => (formOpen = true)}>{t.create}</Button>{:else}<Button href="/admin/pembelian/supplier">{m.tabs.suppliers}</Button>{/if}
          {/snippet}
        </EmptyState>
      {:else}
        <p class="text-[14px] text-muted-foreground">{t.emptyFiltered}</p>
      {/if}
    {:else if items.length > 0}
      <div class="hidden overflow-x-auto rounded-xl border border-border bg-card md:block">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t.table.number}</TableHead>
              <TableHead>{t.table.supplier}</TableHead>
              <TableHead>{t.table.outlet}</TableHead>
              <TableHead>{t.table.status}</TableHead>
              <TableHead class="text-end">{t.table.total}</TableHead>
              <TableHead>{t.table.date}</TableHead>
              <TableHead class="text-end"><span class="sr-only">{t.open}</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each items as o (o.id)}
              <TableRow data-testid="order-row">
                <TableCell class="num text-[13px]">{o.number}</TableCell>
                <TableCell class="text-[13px]">{o.supplier_name}</TableCell>
                <TableCell class="text-[13px]">{o.outlet_name}</TableCell>
                <TableCell><Badge variant={orderTone[o.status]}>{m.status[o.status]}</Badge></TableCell>
                <TableCell numeric>{formatIDR(o.total)}</TableCell>
                <TableCell class="num text-[13px] text-foreground-2">{dateIn(o.created_at, tz)}</TableCell>
                <TableCell class="text-end"><Button size="sm" variant="ghost" href={`/admin/pembelian/${o.id}`}>{t.open}</Button></TableCell>
              </TableRow>
            {/each}
          </TableBody>
        </Table>
      </div>
      <ul class="grid divide-y divide-border-2 rounded-xl border border-border bg-card md:hidden">
        {#each items as o (o.id)}
          <li>
            <a href={`/admin/pembelian/${o.id}`} class="flex items-center justify-between gap-3 px-3.5 py-3">
              <span class="grid min-w-0 gap-0.5">
                <span class="num text-[13px] font-medium">{o.number} · {o.supplier_name}</span>
                <span class="num truncate text-xs text-muted-foreground">{formatIDR(o.total)} · {o.outlet_name}</span>
              </span>
              <Badge variant={orderTone[o.status]}>{m.status[o.status]}</Badge>
            </a>
          </li>
        {/each}
      </ul>
      {#if more}<Button variant="outline" class="justify-self-center" disabled={loading} onclick={() => load(true)}>{t.more}</Button>{/if}
    {/if}
  {/if}
</main>

<OrderForm bind:open={formOpen} order={null} {suppliers} onsaved={(o) => goto(`/admin/pembelian/${o.id}`)} />
