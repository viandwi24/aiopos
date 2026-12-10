<script lang="ts">
// One purchase order (MOD-07). Draft: edit, order, or cancel. Ordered or partly received: receive goods (a part or
// all), cancel only before any receipt. Received or partly received: close the rest. Every number is the server's.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { type Order, PurchasingApi, purchasingProblemText, type Supplier } from "#lib/purchasing/api.js";
import { orderActions, orderTone } from "#lib/purchasing/format.js";
import OrderForm from "#lib/purchasing/order-form.svelte";
import ReceiveDialog from "#lib/purchasing/receive-dialog.svelte";
import { businessStore } from "#lib/shell/instance.js";
import { formatQty } from "#lib/stock/qty.js";
import { dateIn, dateTimeIn } from "#lib/time.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import { page } from "$app/state";

const m = messages.purchasing;
const d = m.detail;
const api = new PurchasingApi(makeApiClient(), () => session.businessId);
const id = $derived(page.params.id ?? "");
const tz = $derived(businessStore.timezone);

let order = $state<Order | null>(null);
let suppliers = $state<Supplier[]>([]);
let loadError = $state<string | null>(null);
let notFound = $state(false);
let editOpen = $state(false);
let receiveOpen = $state(false);
let confirm = $state<"place" | "cancel" | "close">("place");
let confirmOpen = $state(false);
let busy = $state(false);
let dialogError = $state<string | null>(null);

const acts = $derived(order ? orderActions(order.status) : null);
const termDays = $derived(suppliers.find((s) => s.id === order?.supplier_id)?.term_days ?? 0);
const texts = {
  place: { title: d.placeTitle, body: d.placeBody, label: d.place, done: d.placed, destructive: false },
  cancel: { title: d.cancelTitle, body: d.cancelBody, label: d.cancel, done: d.cancelled, destructive: true },
  close: { title: d.closeTitle, body: d.closeBody, label: d.close, done: d.closed, destructive: false },
} as const;

onMount(() => {
  void load();
  void api.suppliers(true).then((r) => {
    if (r.ok) suppliers = r.data.items;
  });
});

async function load() {
  const r = await api.order(id);
  if (r.ok) {
    order = r.data;
    loadError = null;
    return;
  }
  if (r.problem.status === 404) notFound = true;
  else loadError = purchasingProblemText(r.problem);
}

async function run() {
  if (busy) return;
  busy = true;
  dialogError = null;
  const kind = confirm;
  const call = kind === "place" ? api.place(id) : kind === "cancel" ? api.cancel(id) : api.close(id);
  const r = await call;
  busy = false;
  if (r.ok) {
    order = r.data;
    confirmOpen = false;
    toast.success(texts[kind].done);
    return;
  }
  dialogError = purchasingProblemText(r.problem);
}
</script>

<svelte:head><title>{order ? order.number : m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/pembelian" class="inline-flex w-fit items-center gap-1.5 text-[13px] text-foreground-2"><ArrowLeftIcon class="size-4" />{d.back}</a>
  {#if notFound}
    <Alert><AlertDescription>{d.notFound}</AlertDescription></Alert>
  {:else if loadError}
    <Alert variant="destructive" role="alert"><AlertDescription class="flex flex-wrap items-center justify-between gap-3">{loadError}<Button size="sm" variant="outline" onclick={load}>{messages.common.retry}</Button></AlertDescription></Alert>
  {:else if !order || !acts}
    <div class="grid gap-2" role="status" aria-label={d.loading}><Skeleton class="h-8 w-64" /><Skeleton class="h-32 w-full" /></div>
  {:else}
    {@const o = order}
    <PageHeader title={o.number} lead={o.supplier_name}>
      {#snippet actions()}
        <Badge variant={orderTone[o.status]} data-testid="order-status">{m.status[o.status]}</Badge>
        {#if acts.edit}<Button variant="outline" onclick={() => (editOpen = true)} data-testid="order-edit">{d.edit}</Button>{/if}
        {#if acts.cancel}<Button variant="outline" onclick={() => { dialogError = null; confirm = "cancel"; confirmOpen = true; }} data-testid="order-cancel">{d.cancel}</Button>{/if}
        {#if acts.close}<Button variant="outline" onclick={() => { dialogError = null; confirm = "close"; confirmOpen = true; }} data-testid="order-close">{d.close}</Button>{/if}
        {#if acts.place}<Button onclick={() => { dialogError = null; confirm = "place"; confirmOpen = true; }} data-testid="order-place">{d.place}</Button>{/if}
        {#if acts.receive}<Button onclick={() => (receiveOpen = true)} data-testid="order-receive">{d.receive}</Button>{/if}
      {/snippet}
    </PageHeader>

    <dl class="grid gap-3 rounded-xl border border-border bg-card p-4 text-[13px] sm:grid-cols-2 lg:grid-cols-4">
      <div><dt class="text-muted-foreground">{d.supplier}</dt><dd>{order.supplier_name}</dd></div>
      <div><dt class="text-muted-foreground">{d.outlet}</dt><dd>{order.outlet_name}</dd></div>
      <div><dt class="text-muted-foreground">{d.expected}</dt><dd class="num">{order.expected_date ? dateIn(`${order.expected_date}T12:00:00Z`, "UTC") : "–"}</dd></div>
      <div><dt class="text-muted-foreground">{d.note}</dt><dd>{order.note || "–"}</dd></div>
    </dl>

    <h2 class="text-[15px] font-medium">{d.lines}</h2>
    <div class="overflow-x-auto rounded-xl border border-border bg-card">
      <Table data-testid="order-lines">
        <TableHeader>
          <TableRow>
            <TableHead>{d.table.item}</TableHead>
            <TableHead class="text-end">{d.table.ordered}</TableHead>
            <TableHead class="text-end">{d.table.received}</TableHead>
            <TableHead class="text-end">{d.table.cost}</TableHead>
            <TableHead class="text-end">{d.table.total}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {#each order.lines ?? [] as l (l.id)}
            <TableRow>
              <TableCell class="text-[13px]">{l.name}{l.unit ? ` (${l.unit})` : ""}</TableCell>
              <TableCell numeric>{formatQty(l.qty)}</TableCell>
              <TableCell numeric>{formatQty(l.received)}</TableCell>
              <TableCell numeric>{formatIDR(l.unit_cost)}</TableCell>
              <TableCell numeric>{formatIDR(l.line_total)}</TableCell>
            </TableRow>
          {/each}
        </TableBody>
      </Table>
    </div>
    <p class="text-end text-[14px] font-medium">{d.total}: <span class="num">{formatIDR(order.total)}</span></p>

    <h2 class="text-[15px] font-medium">{d.receipts}</h2>
    {#if (order.receipts ?? []).length === 0}
      <p class="text-[13px] text-muted-foreground">{d.noReceipts}</p>
    {:else}
      <ul class="grid gap-3" data-testid="order-receipts">
        {#each order.receipts ?? [] as r (r.id)}
          <li class="grid gap-1 rounded-xl border border-border bg-card p-3.5 text-[13px]">
            <p class="font-medium">{fill(d.receiptTitle, { number: r.number, date: dateTimeIn(r.received_at, tz) })}</p>
            <p class="num text-foreground-2">
              {fill(d.receiptTotal, { total: formatIDR(r.total) })}{r.due_date ? ` · ${fill(d.due, { date: dateIn(`${r.due_date}T12:00:00Z`, "UTC") })}` : ""}{r.cost_updated ? ` · ${d.costUpdated}` : ""}
            </p>
            <ul class="text-muted-foreground">
              {#each r.lines as l (l.id)}<li class="num">{l.name}: {formatQty(l.qty)} × {formatIDR(l.unit_cost)}</li>{/each}
            </ul>
            {#if r.bill_id}<a class="w-fit text-primary" href="/admin/pembelian/hutang">{d.billLink}</a>{/if}
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</main>

{#if order}
  <OrderForm bind:open={editOpen} {order} {suppliers} onsaved={(o) => (order = o)} />
  <ReceiveDialog bind:open={receiveOpen} {order} {termDays} {api} onsaved={(o) => (order = o)} />
  <ConfirmDialog
    bind:open={confirmOpen}
    title={texts[confirm].title}
    description={texts[confirm].body}
    confirmLabel={texts[confirm].label}
    destructive={texts[confirm].destructive}
    {busy}
    error={dialogError}
    onconfirm={run}
  />
{/if}
