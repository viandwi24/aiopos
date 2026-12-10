<script lang="ts">
// Transaction history (CORE-34, K-xx): the paid orders kept on this device, searchable offline by receipt number or
// amount, by shift or day; the detail shows lines with options and discounts, payments, seller and approvers, and
// reprints the receipt marked "SALINAN". "Refund" opens the refund of the order (CORE-24).
import { formatIDR, ReceiptPreview, SegmentedControl } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import ArrowLeftIcon from "phosphor-svelte/lib/ArrowLeft";
import ArrowUUpLeftIcon from "phosphor-svelte/lib/ArrowUUpLeft";
import MagnifyingGlassIcon from "phosphor-svelte/lib/MagnifyingGlass";
import PrinterIcon from "phosphor-svelte/lib/Printer";
import { fill, messages } from "#lib";
import { toast } from "#lib/toast.svelte.js";
import { formatQty } from "../cart";
import { formatClock } from "../clock";
import { percentText } from "../discounts";
import { filterHistory, type HistoryEntry, historyReceipt, lineGrossOf, searchHistory } from "../history";
import { modifierText } from "../modifiers";
import { formatIssuedAt } from "../print/receipt";
import type { CartDiscount, CashierSettings } from "../types";

const m = messages.kasir.history;

interface Props {
  open: boolean;
  settings: CashierSettings;
  outletCode: string;
  shiftId: string | null;
  load: () => Promise<HistoryEntry[]>;
  onreprint: (entry: HistoryEntry) => Promise<boolean>;
  /** Refund of the order shown (CORE-24). */
  onrefund?: (entry: HistoryEntry) => void;
}

let { open = $bindable(), settings, outletCode, shiftId, load, onreprint, onrefund }: Props = $props();

type Scope = "shift" | "today" | "all";
let entries = $state<HistoryEntry[] | null>(null);
let query = $state("");
let scope = $state<Scope>("today");
let selectedId = $state<string | null>(null);
let busy = $state(false);

$effect(() => {
  if (!open) return;
  entries = null;
  query = "";
  selectedId = null;
  scope = shiftId ? "shift" : "today";
  load().then(
    (rows) => (entries = rows),
    () => (entries = []),
  );
});

const tz = $derived(settings.timezone);
const today = $derived(formatIssuedAt(new Date().toISOString(), tz).slice(0, 10));
const scoped = $derived(
  entries === null
    ? []
    : filterHistory(
        entries,
        scope === "shift" && shiftId ? { shiftId } : scope === "today" ? { day: today, timeZone: tz } : "all",
      ),
);
const shown = $derived(searchHistory(scoped, query));
const selected = $derived(entries?.find((e) => e.id === selectedId) ?? null);
const receipt = $derived(selected ? historyReceipt(selected, settings, outletCode) : null);
const scopes = $derived(
  (["shift", "today", "all"] as const)
    .filter((s) => s !== "shift" || shiftId !== null)
    .map((s) => ({ value: s, label: m.scopes[s] })),
);

const who = (e: HistoryEntry, id: string | null | undefined) => (id ? e.names[id] || m.unknown : m.unknown);
const dText = (d: CartDiscount) => (d.kind === "percent" ? `${percentText(d.value)}%` : formatIDR(d.value));

async function reprint(): Promise<void> {
  if (!selected || busy) return;
  busy = true;
  try {
    if (await onreprint(selected)) toast.success(m.reprinted);
    else toast.error(m.reprintFailed);
  } finally {
    busy = false;
  }
}
</script>

{#snippet discountLine(e: HistoryEntry, d: CartDiscount)}
  <p class="text-[12px] text-success-text">
    {fill(messages.kasir.discount.shown, { value: dText(d) })} · {who(e, d.created_by)}{#if d.approval} · {fill(m.approvedBy, { name: who(e, d.approval.approver_id) })}{/if}{#if d.reason} · {fill(m.reason, { reason: d.reason })}{/if}
  </p>
{/snippet}

<Dialog.Root bind:open>
  <Dialog.Content showCloseButton={false} class="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-[820px]" data-testid="history-dialog">
    {#if open}
      {#if selected}
        <div>
          <Button variant="ghost" class="-ms-2 h-[48px] px-2 text-[14px]" onclick={() => (selectedId = null)}>
            <ArrowLeftIcon aria-hidden="true" class="size-5" />{m.back}
          </Button>
        </div>
        <div class="grid gap-6 sm:grid-cols-[1fr_auto]">
          <div class="grid content-start gap-4">
            <Dialog.Header>
              <Dialog.Title class="num">{fill(m.detail, { number: selected.number })}</Dialog.Title>
              <Dialog.Description>
                <span class="num">{formatIssuedAt(selected.closed_at, tz)}</span> · {fill(m.cashier, { name: who(selected, selected.created_by) })}
              </Dialog.Description>
            </Dialog.Header>
            <section class="grid gap-1.5" aria-label={m.lines}>
              <h3 class="text-[13px] font-medium text-foreground-2">{m.lines}</h3>
              <ul class="grid rounded-lg border border-border" data-testid="history-lines">
                {#each selected.lines as l (l.id)}
                  <li class="grid gap-0.5 border-b border-border-2 px-3 py-2 text-[14px] last:border-b-0">
                    <p class="flex justify-between gap-3"><span>{l.name}</span><span class="num">{formatIDR(lineGrossOf(l))}</span></p>
                    <p class="num text-[12px] text-foreground-2">{formatQty(l.qty_milli)} × {formatIDR(l.unit_price)}</p>
                    {#if l.modifiers.length > 0}<p class="text-[12px] text-foreground-2">{fill(messages.kasir.cart.optionsOf, { options: modifierText(l.modifiers) })}</p>{/if}
                    {#if l.note}<p class="text-[12px] text-foreground-2">{l.note}</p>{/if}
                    {#if l.discount}{@render discountLine(selected, l.discount)}{/if}
                  </li>
                {/each}
              </ul>
              {#if selected.discount}{@render discountLine(selected, selected.discount)}{/if}
            </section>
            <dl class="grid gap-1 text-[14px]">
              {#if selected.discount_total > 0}<div class="flex justify-between"><dt class="text-foreground-2">{messages.kasir.cart.discount}</dt><dd class="num">−{formatIDR(selected.discount_total)}</dd></div>{/if}
              {#if selected.service_charge_total > 0}<div class="flex justify-between"><dt class="text-foreground-2">{messages.kasir.cart.service}</dt><dd class="num">{formatIDR(selected.service_charge_total)}</dd></div>{/if}
              {#if selected.tax_total > 0}<div class="flex justify-between"><dt class="text-foreground-2">{selected.tax_inclusive ? messages.kasir.cart.taxIncluded : messages.kasir.cart.tax}</dt><dd class="num">{formatIDR(selected.tax_total)}</dd></div>{/if}
              {#if selected.rounding !== 0}<div class="flex justify-between"><dt class="text-foreground-2">{messages.kasir.cart.rounding}</dt><dd class="num">{formatIDR(selected.rounding)}</dd></div>{/if}
              <div class="flex justify-between border-t border-dashed border-input pt-1 font-semibold"><dt>{messages.kasir.cart.total}</dt><dd class="num" data-testid="history-total">{formatIDR(selected.total)}</dd></div>
            </dl>
            <section class="grid gap-1" aria-label={m.payments}>
              <h3 class="text-[13px] font-medium text-foreground-2">{m.payments}</h3>
              {#each selected.payments as p (p.id)}
                <p class="flex justify-between text-[14px]" data-testid="history-payment">
                  <span>{p.method_name}{#if p.reference} · {fill(m.reference, { reference: p.reference })}{/if}</span>
                  <span class="num">{formatIDR(p.amount)}{#if p.change_due} <span class="text-foreground-2">({m.change} {formatIDR(p.change_due)})</span>{/if}</span>
                </p>
              {/each}
            </section>
            {#if onrefund}
              <Button variant="outline" class="h-[52px] text-[15px]" data-testid="history-refund" onclick={() => selected && onrefund(selected)}>
                <ArrowUUpLeftIcon aria-hidden="true" class="size-5" />{messages.kasir.refund.open}
              </Button>
            {:else}
              <p class="text-[13px] text-muted-foreground">{m.refundsLater}</p>
            {/if}
            <Button class="h-[56px] text-[16px] font-semibold" disabled={busy} data-testid="history-reprint" onclick={reprint}>
              <PrinterIcon aria-hidden="true" class="size-5" />{m.reprint}
            </Button>
          </div>
          {#if receipt}
            <div class="hidden max-h-[70dvh] overflow-y-auto rounded-lg bg-secondary p-3 sm:block">
              <ReceiptPreview data={receipt} copy paper={settings.receipt?.paper === 80 ? 80 : 58} />
            </div>
          {/if}
        </div>
      {:else}
        <Dialog.Header>
          <Dialog.Title>{m.title}</Dialog.Title>
          <Dialog.Description>{m.lead}</Dialog.Description>
        </Dialog.Header>
        <div class="flex flex-wrap gap-2">
          <label class="relative min-w-[240px] flex-1">
            <span class="sr-only">{m.search}</span>
            <MagnifyingGlassIcon aria-hidden="true" class="pointer-events-none absolute start-3 top-1/2 size-5 -translate-y-1/2 text-muted-foreground" />
            <input
              type="search"
              class="h-[48px] w-full rounded-lg border border-border bg-muted ps-10 pe-3 text-[15px] focus-visible:border-ring focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring"
              placeholder={m.search}
              data-no-scan
              data-testid="history-search"
              bind:value={query}
            />
          </label>
          <SegmentedControl options={scopes} value={scope} label={m.scope} testid="history-scope" onchange={(v) => (scope = v)} />
        </div>
        {#if entries === null}
          <p class="text-[14px] text-foreground-2" role="status">{m.loading}</p>
        {:else if shown.length === 0}
          <Alert><AlertDescription data-testid="history-empty">{scoped.length === 0 ? m.empty : m.noMatch}</AlertDescription></Alert>
        {:else}
          <ul class="grid max-h-[55dvh] overflow-y-auto rounded-lg border border-border" data-testid="history-list">
            {#each shown as e (e.id)}
              <li class="border-b border-border-2 last:border-b-0">
                <button
                  type="button"
                  class="flex min-h-[56px] w-full items-center justify-between gap-3 px-3 py-2 text-start hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring"
                  data-testid="history-row"
                  onclick={() => (selectedId = e.id)}
                >
                  <span class="grid gap-0.5">
                    <span class="text-[14px] font-medium"><span class="num">{e.number}</span>{#if e.customer_name} · {e.customer_name}{/if}</span>
                    <span class="text-[12px] text-foreground-2"><span class="num">{formatClock(e.closed_at, tz)}</span> · {fill(m.items, { count: e.lines.length })} · {e.payments.map((p) => p.method_name).join(", ")}</span>
                  </span>
                  <span class="grid justify-items-end gap-0.5">
                    <span class="num text-[15px] font-semibold">{formatIDR(e.total)}</span>
                    {#if e.status !== "paid"}<span class="text-[12px] text-warning-text" data-testid="history-status">{m.status[e.status as "refunded"] ?? e.status}</span>{/if}
                  </span>
                </button>
              </li>
            {/each}
          </ul>
        {/if}
        <Dialog.Footer>
          <Button variant="outline" class="h-[48px]" onclick={() => (open = false)}>{m.close}</Button>
        </Dialog.Footer>
      {/if}
    {/if}
  </Dialog.Content>
</Dialog.Root>
