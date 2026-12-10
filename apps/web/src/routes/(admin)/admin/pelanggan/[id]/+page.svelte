<script lang="ts">
// One customer (CORE-30 rule 3): contact, kasbon summary and history, recent purchases, and the phone conflict a
// cashier left for the admin to decide. Every rupiah figure is the server's.
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@pos/ui/ui/table";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import WarningIcon from "phosphor-svelte/lib/Warning";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import ConsentCard from "#lib/broadcast/consent-card.svelte";
import { consentCardVisible } from "#lib/broadcast/pure.js";
import { fill } from "#lib/catalog/text.js";
import AddressEdit from "#lib/customers/address-edit.svelte";
import { type Customer, type CustomerDetail, CustomersApi } from "#lib/customers/api.js";
import CustomerSheet from "#lib/customers/customer-sheet.svelte";
import MemberCard from "#lib/customers/member-card.svelte";
import {
  canManage,
  canSetLimit,
  customerProblemText,
  dayText,
  dueNote,
  ordersHref,
  phoneHolder,
  phoneText,
  receivableTone,
} from "#lib/customers/rules.js";
import { dayIn } from "#lib/home/summary.js";
import { modulesStore } from "#lib/platform/instance.js";
import { businessStore } from "#lib/shell/instance.js";
import { dateIn, dateTimeIn } from "#lib/time.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import { page } from "$app/state";

const m = messages.customers;
const d = m.detail;
const r = m.receivables;
const c = m.conflict;
const api = new CustomersApi(makeApiClient(), () => session.businessId);

let customer = $state<CustomerDetail | null>(null);
let error = $state<string | null>(null);
let editOpen = $state(false);
let archiveOpen = $state(false);
let archiveBusy = $state(false);
let archiveError = $state<string | null>(null);
let restoring = $state(false);
let holder = $state<Customer | null>(null);
let holderLoaded = $state(false);
let moveOpen = $state(false);
let conflictBusy = $state(false);
let conflictError = $state<string | null>(null);

const id = $derived(page.params.id ?? "");
const tz = $derived(businessStore.timezone);
const today = $derived(dayIn(tz));
const member = $derived(session.business);
const manage = $derived(canManage(member));
const openCount = $derived(customer ? customer.receivables.filter((x) => x.status === "open").length : 0);

async function load(target: string) {
  error = null;
  const result = await api.get(target);
  if (target !== id) return;
  if (!result.ok) {
    error = result.problem.status === 404 ? d.notFound : customerProblemText(result.problem);
    return;
  }
  customer = result.data;
  void findHolder(result.data);
}

/** The customer that holds the conflicting number now, searched by that number (archived ones too). */
async function findHolder(of: CustomerDetail) {
  holder = null;
  holderLoaded = false;
  const phone = of.phone_conflict;
  if (!phone) return;
  const found = await api.list({ q: phone, include_archived: true }, null, 20);
  if (customer?.id !== of.id) return;
  holder = found.ok ? phoneHolder(phone, of.id, found.data.items) : null;
  holderLoaded = true;
}

$effect(() => {
  customer = null;
  void load(id);
});

/** A PATCH or archive answers the customer without history: keep the history read before. */
function merge(next: Customer) {
  if (customer) customer = { ...customer, ...next };
  void findHolder(customer ?? { ...next, receivables: [], orders: [] });
}

async function archive() {
  if (!customer || archiveBusy) return;
  archiveBusy = true;
  archiveError = null;
  const result = await api.archive(customer.id);
  archiveBusy = false;
  if (!result.ok) {
    archiveError = customerProblemText(result.problem);
    return;
  }
  archiveOpen = false;
  merge(result.data);
  toast.success(d.archived);
}

async function restore() {
  if (!customer || restoring) return;
  restoring = true;
  const result = await api.update(customer.id, { restore: true });
  restoring = false;
  if (!result.ok) {
    toast.error(customerProblemText(result.problem));
    return;
  }
  merge(result.data);
  toast.success(d.restored);
}

/** Keep the number this customer has (or none): setting the phone decides the conflict. */
async function keepPhone() {
  if (!customer || conflictBusy) return;
  conflictBusy = true;
  conflictError = null;
  const result = await api.update(customer.id, { phone: customer.phone });
  conflictBusy = false;
  if (!result.ok) {
    conflictError = customerProblemText(result.problem);
    return;
  }
  merge(result.data);
  toast.success(c.resolved);
}

/**
 * Give the number to this customer. With a holder the server moves it in one transaction (cleared there, set here,
 * both audited), so a failure halfway never leaves the number on nobody; without one it is simply set.
 */
async function movePhone() {
  if (!customer?.phone_conflict || conflictBusy) return;
  conflictBusy = true;
  conflictError = null;
  const result = holder
    ? await api.takePhone(customer.id, holder.id)
    : await api.update(customer.id, { phone: customer.phone_conflict });
  conflictBusy = false;
  if (!result.ok) {
    conflictError = customerProblemText(result.problem);
    return;
  }
  moveOpen = false;
  merge(result.data);
  toast.success(c.resolved);
}

const orderStatus = messages.orders.status as Record<string, string>;
</script>

<svelte:head>
  <title>{customer?.name ?? m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <a href="/admin/pelanggan" class="inline-flex items-center gap-1.5 justify-self-start text-[13px] text-brand-text hover:underline">
    <ArrowLeftIcon class="size-3.5" aria-hidden="true" />{d.back}
  </a>

  {#if error}
    <Alert variant="destructive" role="alert">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {error}
        <Button size="sm" variant="outline" onclick={() => load(id)}>{messages.common.retry}</Button>
      </AlertDescription>
    </Alert>
  {:else if !customer}
    <div class="grid gap-3" role="status" aria-label={m.loading}>
      <Skeleton class="h-9 w-64" />
      <Skeleton class="h-48 w-full rounded-xl" />
    </div>
  {:else}
    <PageHeader title={customer.name} lead={customer.phone ? phoneText(customer.phone) : m.noPhone}>
      {#snippet actions()}
        {#if customer && manage}
          {#if customer.archived_at}
            <Button variant="outline" disabled={restoring} onclick={restore}>{d.restore}</Button>
          {:else}
            <Button variant="outline" onclick={() => { archiveError = null; archiveOpen = true; }} data-testid="customer-archive">{d.archive}</Button>
          {/if}
          <Button onclick={() => (editOpen = true)} data-testid="customer-edit">{d.edit}</Button>
        {/if}
      {/snippet}
    </PageHeader>

    {#if customer.archived_at}
      <Alert><AlertDescription>{d.archivedNote}</AlertDescription></Alert>
    {/if}

    {#if customer.phone_conflict}
      <section class="grid gap-3 rounded-xl border border-warning bg-warning-soft p-4" data-testid="phone-conflict">
        <div class="flex items-start gap-2.5 text-warning-text">
          <WarningIcon class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          <div class="grid gap-1">
            <h2 class="text-[15px] font-semibold">{c.title}</h2>
            <p class="text-[14px]">{fill(c.lead, { phone: phoneText(customer.phone_conflict) })}</p>
          </div>
        </div>
        <div class="grid gap-2 sm:grid-cols-2">
          <div class="grid gap-0.5 rounded-lg border border-border bg-card p-3">
            <span class="text-xs text-muted-foreground">{c.thisCustomer}</span>
            <span class="text-[14px] font-medium">{customer.name}</span>
            <span class="font-mono text-[13px]">{fill(c.current, { phone: customer.phone ? phoneText(customer.phone) : m.noPhone })}</span>
          </div>
          <div class="grid gap-0.5 rounded-lg border border-border bg-card p-3">
            <span class="text-xs text-muted-foreground">{c.otherCustomer}</span>
            {#if holder}
              <a href={`/admin/pelanggan/${holder.id}`} class="text-[14px] font-medium text-brand-text hover:underline">{holder.name}</a>
              <span class="font-mono text-[13px]">{phoneText(holder.phone)}</span>
            {:else if holderLoaded}
              <span class="text-[13px] text-muted-foreground">{c.unknownOther}</span>
            {:else}
              <Skeleton class="h-5 w-32" />
            {/if}
          </div>
        </div>
        {#if conflictError && !moveOpen}
          <p class="text-[13px] text-destructive-text" role="alert">{conflictError}</p>
        {/if}
        {#if manage}
          <div class="flex flex-wrap gap-2">
            <Button variant="outline" disabled={conflictBusy} onclick={keepPhone} data-testid="conflict-keep">{c.keep}</Button>
            <Button disabled={conflictBusy || !holderLoaded} onclick={() => { conflictError = null; moveOpen = true; }} data-testid="conflict-move">{c.move}</Button>
          </div>
        {/if}
      </section>
    {/if}

    <div class="grid gap-[14px] lg:grid-cols-[1fr_2fr]">
      <div class="grid content-start gap-[14px]">
        <Panel title={d.summary} testid="customer-summary">
          <dl class="grid grid-cols-2 gap-3">
            <div class="col-span-2 grid gap-0.5">
              <dt class="text-xs text-muted-foreground">{d.outstanding}</dt>
              <dd class="num text-[22px] font-medium">{formatIDR(customer.outstanding)}</dd>
            </div>
            <div class="grid gap-0.5">
              <dt class="text-xs text-muted-foreground">{d.nextDue}</dt>
              <dd class="num text-[14px]">{customer.next_due_date ? dayText(customer.next_due_date) : messages.common.none}</dd>
            </div>
            <div class="grid gap-0.5">
              <dt class="text-xs text-muted-foreground">{d.openCount}</dt>
              <dd class="num text-[14px]">{openCount}</dd>
            </div>
            <div class="col-span-2 grid gap-0.5">
              <dt class="text-xs text-muted-foreground">{d.limit}</dt>
              <dd class="num text-[14px]">{customer.receivable_limit === null ? m.noLimit : formatIDR(customer.receivable_limit)}</dd>
            </div>
          </dl>
        </Panel>
        {#if customer && manage && !customer.archived_at}
          <MemberCard {api} {customer} onissued={(at) => { if (customer) customer = { ...customer, member_card_issued_at: at }; }} />
        {/if}
        {#if customer && consentCardVisible(session.can("broadcast.consent"), modulesStore)}<ConsentCard customerId={customer.id} />{/if}
        <Panel title={d.contact}>
          <dl class="grid gap-3 text-[14px]">
            <div class="grid gap-0.5">
              <dt class="text-xs text-muted-foreground">{d.phone}</dt>
              <dd class="font-mono">{customer.phone ? phoneText(customer.phone) : m.noPhone}</dd>
            </div>
            <div class="grid gap-0.5">
              <dt class="text-xs text-muted-foreground">{d.note}</dt>
              <dd class="whitespace-pre-line">{customer.note ?? messages.common.none}</dd>
            </div>
            {#if manage}<AddressEdit {api} {customer} onsaved={merge} />{/if}
            <div class="grid gap-0.5">
              <dt class="text-xs text-muted-foreground">{d.since}</dt>
              <dd>{dateIn(customer.created_at, tz)}</dd>
            </div>
          </dl>
        </Panel>
      </div>

      <div class="grid content-start gap-[14px]">
        <Panel title={d.receivables} testid="customer-receivables">
          {#if customer.receivables.length === 0}
            <p class="text-[14px] text-muted-foreground">{d.noReceivables}</p>
          {:else}
            <ul class="grid divide-y divide-border-2 rounded-lg border border-border">
              {#each customer.receivables as rec (rec.id)}
                {@const note = dueNote(rec, today)}
                <li>
                  <a href={`/admin/pelanggan/kasbon/${rec.id}`} class="flex items-center justify-between gap-3 px-3 py-2.5 hover:bg-muted">
                    <span class="grid min-w-0 gap-0.5">
                      <span class="font-mono text-[13px] font-medium">{rec.order_number}</span>
                      <span class="truncate text-xs text-muted-foreground">{r.table.due} {dayText(rec.due_date)}{#if note} · {note}{/if}</span>
                    </span>
                    <span class="grid justify-items-end gap-1">
                      <span class="num text-[14px] font-medium">{formatIDR(rec.status === "open" ? rec.outstanding : rec.amount)}</span>
                      <Badge variant={receivableTone(rec)}>{r.status[rec.status]}</Badge>
                    </span>
                  </a>
                </li>
              {/each}
            </ul>
          {/if}
        </Panel>

        <Panel title={d.orders}>
          {#snippet action()}
            <a href={customer ? ordersHref(customer.id) : "/admin/transaksi"} class="text-brand-text hover:underline" data-testid="customer-orders-link">{d.allOrders}</a>
          {/snippet}
          {#if customer.orders.length === 0}
            <p class="text-[14px] text-muted-foreground">{d.noOrders}</p>
          {:else}
            <div class="overflow-x-auto rounded-lg border border-border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{messages.orders.table.number}</TableHead>
                    <TableHead>{messages.orders.table.time}</TableHead>
                    <TableHead class="text-end">{messages.orders.table.total}</TableHead>
                    <TableHead>{messages.orders.table.status}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {#each customer.orders as order (order.id)}
                    <TableRow>
                      <TableCell class="font-mono text-[13px]">
                        <a href={`/admin/transaksi/${order.id}`} class="font-medium text-brand-text hover:underline">{order.number}</a>
                      </TableCell>
                      <TableCell class="num text-[13px]">{dateTimeIn(order.created_at, tz)}</TableCell>
                      <TableCell numeric>{formatIDR(order.total)}</TableCell>
                      <TableCell class="text-[13px]">{orderStatus[order.status] ?? order.status}</TableCell>
                    </TableRow>
                  {/each}
                </TableBody>
              </Table>
            </div>
          {/if}
        </Panel>
      </div>
    </div>

    <CustomerSheet bind:open={editOpen} {customer} {api} mayLimit={canSetLimit(member)} onsaved={merge} />
    <ConfirmDialog
      bind:open={archiveOpen}
      title={fill(d.archiveTitle, { name: customer.name })}
      description={d.archiveLead}
      confirmLabel={d.archive}
      destructive
      busy={archiveBusy}
      error={archiveError}
      onconfirm={archive}
    />
    {#if customer.phone_conflict}
      <ConfirmDialog
        bind:open={moveOpen}
        title={fill(c.moveTitle, { phone: phoneText(customer.phone_conflict), name: customer.name })}
        description={holder ? fill(c.moveLead, { other: holder.name, name: customer.name }) : undefined}
        confirmLabel={c.move}
        busy={conflictBusy}
        error={conflictError}
        onconfirm={movePhone}
      />
    {/if}
  {/if}
</main>
