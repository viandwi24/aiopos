<script lang="ts">
// K-19 Pelanggan (CORE-30, CORE-20): search the customers on this device by name or number, add one offline, use
// one on the order, and see a customer's open kasbon with "Bayar kasbon". The list and the kasbon come from the
// engine (local tables with the outbox over them); this component only shows them and asks.
import { Field, formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import MagnifyingGlassIcon from "phosphor-svelte/lib/MagnifyingGlass";
import { fill, messages } from "#lib";
import {
  type Customer,
  type Kasbon,
  kasbonOf,
  MAX_CUSTOMER_NAME,
  outstandingOf,
  searchCustomers,
} from "../customers";
import type { CreateCustomerResult } from "../engine-customers";

const m = messages.kasir.customers;
const k = messages.kasir.kasbon;

interface Props {
  open: boolean;
  customers: Customer[];
  kasbon: Kasbon[];
  /** The customer on the order, if any. */
  selectedId: string | null;
  /** Today in the business time zone (YYYY-MM-DD), for "lewat jatuh tempo". */
  today: string;
  /** Opens straight on the form for a new customer. */
  adding?: boolean;
  onpick?: (c: Customer | null) => Promise<"ok" | "locked" | "busy">;
  oncreate: (input: { name: string; phone: string; note: string }) => Promise<CreateCustomerResult>;
  onrepay: (c: Customer) => void;
}

let {
  open = $bindable(),
  customers,
  kasbon,
  selectedId,
  today,
  adding = false,
  onpick,
  oncreate,
  onrepay,
}: Props = $props();

let query = $state("");
let viewingId = $state<string | null>(null);
let form = $state(false);
let name = $state("");
let phone = $state("");
let note = $state("");
let error = $state<string | null>(null);
let busy = $state(false);

$effect(() => {
  if (open) {
    query = "";
    viewingId = null;
    form = adding;
    name = "";
    phone = "";
    note = "";
    error = null;
  }
});

const shown = $derived(searchCustomers(customers, query, 50));
const viewing = $derived(customers.find((c) => c.id === viewingId) ?? null);
const viewingKasbon = $derived(viewing ? kasbonOf(kasbon, viewing.id) : []);
const viewingDebt = $derived(viewing ? outstandingOf(kasbon, viewing.id) : 0);

async function pick(c: Customer | null) {
  if (!onpick || busy) return;
  busy = true;
  const r = await onpick(c);
  busy = false;
  if (r === "ok") open = false;
  else error = r === "locked" ? m.locked : m.failedPick;
}

async function save() {
  if (busy) return;
  busy = true;
  error = null;
  const r = await oncreate({ name, phone, note });
  busy = false;
  if (!r.ok) {
    error = m.problems[r.reason] ?? m.problems.failed;
    return;
  }
  form = false;
  if (onpick) await pick(r.customer);
  else viewingId = r.customer.id;
}
</script>

<Dialog.Root bind:open>
  <Dialog.Content class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[560px]" data-testid="customer-dialog">
    {#if form}
      <Dialog.Header>
        <Dialog.Title>{m.addTitle}</Dialog.Title>
        <Dialog.Description>{m.consent}</Dialog.Description>
      </Dialog.Header>
      <form class="grid gap-3" onsubmit={(e) => { e.preventDefault(); void save(); }}>
        <Field label={m.name} touch required placeholder={m.namePlaceholder} maxlength={MAX_CUSTOMER_NAME} data-no-scan data-testid="customer-name" bind:value={name} />
        <Field label={m.phone} touch type="tel" inputmode="tel" placeholder={m.phonePlaceholder} data-no-scan data-testid="customer-phone" bind:value={phone} />
        <Field label={m.note} touch data-no-scan bind:value={note} />
        {#if error}<Alert variant="destructive" data-testid="customer-error"><AlertDescription>{error}</AlertDescription></Alert>{/if}
        <Dialog.Footer>
          <Button type="button" variant="outline" class="h-[48px]" disabled={busy} onclick={() => (adding ? (open = false) : (form = false))}>{m.cancel}</Button>
          <Button type="submit" class="h-[48px]" disabled={busy} data-testid="customer-save">{m.save}</Button>
        </Dialog.Footer>
      </form>
    {:else if viewing}
      <Dialog.Header>
        <Dialog.Title>{viewing.name}</Dialog.Title>
        <Dialog.Description>{viewing.phone ?? ""}</Dialog.Description>
      </Dialog.Header>
      <dl class="grid grid-cols-2 gap-2 rounded-lg border border-border bg-surface-sunken p-3 text-[14px]">
        <div><dt class="text-foreground-2">{k.total}</dt><dd class="num text-[18px] font-semibold" data-testid="customer-debt">{formatIDR(viewingDebt)}</dd></div>
        <div><dt class="text-foreground-2">{k.limit}</dt><dd class="num text-[18px]">{viewing.receivable_limit === null ? k.noLimit : formatIDR(viewing.receivable_limit)}</dd></div>
      </dl>
      <section class="grid gap-1.5" aria-label={k.list}>
        <h3 class="text-[13px] font-medium text-foreground-2">{k.list}</h3>
        {#if viewingKasbon.length === 0}
          <p class="text-[14px] text-foreground-2">{k.empty}</p>
        {:else}
          <ul class="grid rounded-lg border border-border" data-testid="kasbon-list">
            {#each viewingKasbon as item (item.id)}
              <li class="flex items-center justify-between gap-3 border-b border-border-2 px-3 py-2 text-[14px] last:border-b-0">
                <span class="grid gap-0.5">
                  <span class="num">{fill(k.order, { number: item.order_number })}</span>
                  <span class="text-[12px] {item.due_date < today ? 'font-medium text-destructive-text' : 'text-foreground-2'}">
                    {fill(k.due, { date: item.due_date })}{#if item.due_date < today} · {k.overdue}{/if}{#if item.pending} · {k.pending}{/if}
                  </span>
                </span>
                <span class="num font-medium">{formatIDR(item.outstanding)}</span>
              </li>
            {/each}
          </ul>
        {/if}
      </section>
      {#if error}<Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <Dialog.Footer class="flex-wrap gap-2">
        <Button variant="ghost" class="me-auto h-[48px]" onclick={() => (viewingId = null)}>{m.back}</Button>
        {#if viewingDebt > 0}
          <Button variant="outline" class="h-[48px]" data-testid="repay-open" onclick={() => { open = false; onrepay(viewing); }}>{messages.kasir.repay.open}</Button>
        {/if}
        {#if onpick && selectedId !== viewing.id}
          <Button class="h-[48px]" disabled={busy} data-testid="customer-use" onclick={() => pick(viewing)}>{m.useForOrder}</Button>
        {/if}
      </Dialog.Footer>
    {:else}
      <Dialog.Header>
        <Dialog.Title>{m.title}</Dialog.Title>
        <Dialog.Description>{m.lead}</Dialog.Description>
      </Dialog.Header>
      <label class="relative">
        <span class="sr-only">{m.search}</span>
        <MagnifyingGlassIcon aria-hidden="true" class="pointer-events-none absolute start-3 top-1/2 size-5 -translate-y-1/2 text-muted-foreground" />
        <input
          type="search"
          class="h-[48px] w-full rounded-lg border border-border bg-muted ps-10 pe-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
          placeholder={m.search}
          data-no-scan
          data-testid="customer-search"
          bind:value={query}
        />
      </label>
      {#if shown.length === 0}
        <p class="text-[14px] text-foreground-2" data-testid="customer-empty">{query.trim() ? fill(m.none, { query: query.trim() }) : m.empty}</p>
      {:else}
        <ul class="grid max-h-[45dvh] overflow-y-auto rounded-lg border border-border" data-testid="customer-list">
          {#each shown as c (c.id)}
            {@const debt = outstandingOf(kasbon, c.id)}
            <li class="flex items-center gap-2 border-b border-border-2 ps-3 pe-1 last:border-b-0">
              <button type="button" class="grid min-h-[56px] flex-1 gap-0.5 py-2 text-start hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring" data-testid="customer-row" onclick={() => (viewingId = c.id)}>
                <span class="text-[15px] font-medium">{c.name}{#if selectedId === c.id} · <span class="text-success-text">{m.picked}</span>{/if}</span>
                <span class="text-[12px] text-foreground-2"><span class="num">{c.phone ?? ""}</span>{#if c.phone} · {/if}{debt > 0 ? fill(m.debt, { amount: formatIDR(debt) }) : m.noDebt}</span>
              </button>
              {#if onpick && selectedId !== c.id}
                <Button variant="outline" class="h-[48px]" disabled={busy} data-testid="customer-pick" onclick={() => pick(c)}>{m.pick}</Button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
      {#if error}<Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>{/if}
      <Dialog.Footer class="flex-wrap gap-2">
        {#if onpick && selectedId}
          <Button variant="ghost" class="me-auto h-[48px]" disabled={busy} data-testid="customer-remove" onclick={() => pick(null)}>{m.remove}</Button>
        {/if}
        <Button variant="outline" class="h-[48px]" onclick={() => (open = false)}>{m.close}</Button>
        <Button class="h-[48px]" data-testid="customer-add" onclick={() => { form = true; error = null; }}>{m.add}</Button>
      </Dialog.Footer>
    {/if}
  </Dialog.Content>
</Dialog.Root>
