<script lang="ts">
// The cart (DESIGN.md 3.12): header with the receipt number and order type, the lines (the only part that scrolls),
// the totals on `surface-sunken`, then one big Bayar with the amount in it. Extension points: extensions.ts.
import type { OrderResult } from "@pos/contracts";
import { formatIDR, SegmentedControl, TouchButton } from "@pos/ui";
import { Slot } from "@pos/ui/modules";
import { Button } from "@pos/ui/ui/button";
import * as Dialog from "@pos/ui/ui/dialog";
import * as Empty from "@pos/ui/ui/empty";
import ShoppingCartIcon from "phosphor-svelte/lib/ShoppingCart";
import TagIcon from "phosphor-svelte/lib/Tag";
import type { Snippet } from "svelte";
import { fill, messages } from "#lib";
import { activeLines } from "../cart";
import { percentText } from "../discounts";
import type { SaveState } from "../engine";
import type { CartAction } from "../extensions";
import { chargeRows } from "../pricing";
import type { Cart, CartLine as Line, OrderType } from "../types";
import CartLine from "./cart-line.svelte";

const m = messages.kasir.cart;

interface Props {
  cart: Cart;
  totals: OrderResult;
  save: SaveState;
  /** Show the order type choice (CORE-11 rule 6: retail switches it off). */
  orderTypes?: boolean;
  onordertype?: (type: OrderType) => void;
  onpay: () => void;
  onstep: (lineId: string, deltaMilli: number) => void;
  onedit: (lineId: string) => void;
  onremove: (lineId: string) => void;
  onnote: (lineId: string, note: string) => void;
  onclear: () => void;
  onretry: () => void;
  /** Line and order discounts (CORE-12). Without them there are no discount buttons. */
  onlinediscount?: (lineId: string) => void;
  onorderdiscount?: () => void;
  /** Shown on top of the cart, e.g. the open-bill strip (CORE-14). */
  banner?: Snippet;
  /** Part payments an open bill already took (CORE-15): the cart shows them and Bayar asks only the rest. */
  paid?: number;
  /** Bayar can wait for a reason the banner explains (another device holds the bill). */
  payBlocked?: boolean;
  /** Extension points (extensions.ts). Empty today. */
  actions?: CartAction[];
  adjustments?: Snippet<[Cart]>;
  lineActions?: Snippet<[Line]>;
}

let {
  cart,
  totals,
  save,
  orderTypes = false,
  onordertype,
  onpay,
  onstep,
  onedit,
  onremove,
  onnote,
  onclear,
  onretry,
  onlinediscount,
  onorderdiscount,
  banner,
  paid = 0,
  payBlocked = false,
  actions = [],
  adjustments,
  lineActions,
}: Props = $props();

const lines = $derived(activeLines(cart));
const count = $derived(lines.length);
const rate = (bp: number) => percentText(bp);
const taxLabel = $derived(
  fill(cart.pricing.tax_inclusive ? m.taxIncludedRate : m.taxRate, { rate: rate(cart.pricing.tax_rate_bp) }),
);
const serviceLabel = $derived(fill(m.serviceRate, { rate: rate(cart.pricing.service_charge_bp) }));
// PAR-16: one row per extra fee and per tax when the business has several taxes or extra fees; none otherwise.
const extraRows = $derived.by(() => {
  const r = chargeRows(cart.pricing, cart.order_type, totals);
  return { fees: r.fees ?? [], taxes: r.taxes ?? [] };
});
const od = $derived(cart.discount ?? null);
const dm = messages.kasir.discount;
const typeOptions = $derived(
  (["dine_in", "takeaway", "delivery"] as const).map((t) => ({
    value: t,
    label: messages.kasir.orderTypes[t],
  })),
);
let confirmClear = $state(false);
const due = $derived(Math.max(totals.total - paid, 0));
</script>

<section class="flex h-full min-h-0 flex-col border-s border-border bg-card" aria-label={m.title}>
  <header class="grid gap-2 border-b border-border px-4 pt-3 pb-3">
    {@render banner?.()}
    <div class="flex items-baseline justify-between gap-3">
      <h2 class="text-[15px] font-semibold">{m.title}</h2>
      <p class="text-[12px] text-foreground-2">
        <span class="sr-only">{m.number}</span>
        <span class="num text-foreground" data-testid="receipt-number">{cart.number}</span>
        {#if count > 0}<span class="num"> · {fill(m.items, { count })}</span>{/if}
      </p>
    </div>
    {#if orderTypes && onordertype}
      <SegmentedControl
        class="w-full [&>button]:flex-1"
        options={typeOptions}
        value={cart.order_type}
        label={messages.kasir.header.orderType}
        testid="order-type"
        onchange={onordertype}
      />
    {/if}
    <Slot name="cashier.order_header" props={{ cart }} />
  </header>

  <div class="min-h-0 flex-1 overflow-y-auto px-4">
    {#if lines.length === 0}
      <Empty.Root class="h-full p-6">
        <Empty.Header>
          <Empty.Media variant="icon"><ShoppingCartIcon aria-hidden="true" /></Empty.Media>
          <Empty.Title>{m.emptyTitle}</Empty.Title>
          <Empty.Description>{m.empty}</Empty.Description>
        </Empty.Header>
      </Empty.Root>
    {:else}
      <ul aria-label={m.lines}>
        {#each lines as line, i (line.id)}
          <CartLine {line} {onstep} {onedit} {onremove} {onnote} ondiscount={onlinediscount} lineDiscount={totals.lines[i]?.line_discount ?? 0} {lineActions} />
        {/each}
      </ul>
    {/if}
  </div>

  {#if onorderdiscount && lines.length > 0}
    <div class="flex items-center justify-between gap-2 border-t border-border px-4 py-1.5">
      <Button variant="ghost" class="-ms-2 h-[48px] px-2 text-[14px]" data-testid="order-discount-open" onclick={onorderdiscount}>
        <TagIcon aria-hidden="true" class="size-5" />{dm.order}
      </Button>
      {#if od}
        <p class="min-w-0 truncate text-end text-[12px] text-success-text" data-testid="order-discount">
          {fill(dm.shown, { value: od.kind === "percent" ? `${percentText(od.value)}%` : formatIDR(od.value) })}{#if od.approver_name} · {fill(dm.approvedBy, { name: od.approver_name })}{/if}
        </p>
      {/if}
    </div>
  {/if}
  {@render adjustments?.(cart)}
  <Slot name="cashier.order_actions" props={{ cart }} />

  <dl class="grid gap-1 border-t border-border bg-surface-sunken px-4 pt-3 pb-2 text-[14px]">
    <div class="flex justify-between"><dt class="text-foreground-2">{m.subtotal}</dt><dd class="num" data-testid="subtotal">{formatIDR(totals.subtotal)}</dd></div>
    {#if totals.discount_total > 0}
      <div class="flex justify-between"><dt class="text-foreground-2">{m.discount}</dt><dd class="num" data-testid="discount-total">−{formatIDR(totals.discount_total)}</dd></div>
    {/if}
    {#if totals.service_charge_total > 0}
      <div class="flex justify-between"><dt class="text-foreground-2">{serviceLabel}</dt><dd class="num" data-testid="service-total">{formatIDR(totals.service_charge_total)}</dd></div>
    {/if}
    {#each extraRows.fees as f (f.label)}
      <div class="flex justify-between"><dt class="text-foreground-2">{f.label}</dt><dd class="num" data-testid="fee-total">{formatIDR(f.amount)}</dd></div>
    {/each}
    {#each extraRows.taxes as x (x.label)}
      <div class="flex justify-between"><dt class="text-foreground-2">{x.label}</dt><dd class="num" data-testid="tax-line">{formatIDR(x.amount)}</dd></div>
    {/each}
    {#if totals.tax_total > 0 && extraRows.taxes.length === 0}
      <div class="flex justify-between"><dt class="text-foreground-2">{taxLabel}</dt><dd class="num" data-testid="tax-total">{formatIDR(totals.tax_total)}</dd></div>
    {/if}
    {#if totals.rounding !== 0}
      <div class="flex justify-between"><dt class="text-foreground-2">{m.rounding}</dt><dd class="num" data-testid="rounding-total">{formatIDR(totals.rounding)}</dd></div>
    {/if}
    <div class="mt-1 flex items-baseline justify-between border-t border-dashed border-input pt-2">
      <dt class="text-[15px] font-semibold">{m.total}</dt>
      <dd class="num text-[22px] font-semibold tracking-[-0.5px]" data-testid="total">{formatIDR(totals.total)}</dd>
    </div>
    {#if paid > 0}
      <div class="flex justify-between"><dt class="text-foreground-2">{messages.kasir.bills.paidSoFar}</dt><dd class="num" data-testid="paid-so-far">−{formatIDR(paid)}</dd></div>
      <div class="flex justify-between font-semibold"><dt>{messages.kasir.bills.due}</dt><dd class="num" data-testid="due">{formatIDR(due)}</dd></div>
    {/if}
  </dl>

  <div class="grid gap-2 bg-surface-sunken px-4 pb-4">
    {#if save === "error"}
      <p class="flex items-center justify-between gap-2 text-[13px] text-destructive-text" role="alert">
        <span>{m.saveFailed}</span>
        <Button variant="outline" class="h-[44px]" onclick={onretry}>{m.retry}</Button>
      </p>
    {:else}
      <p class="sr-only" role="status" data-testid="save-state">{save === "saving" ? m.saving : m.saved}</p>
    {/if}
    <TouchButton
      touch="pay"
      class="w-full justify-between text-[17px]"
      disabled={lines.length === 0 || payBlocked}
      onclick={onpay}
      aria-label={fill(m.payLabel, { total: formatIDR(due) })}
      data-testid="pay"
    >
      <span>{m.pay}</span><span class="num">{formatIDR(due)}</span>
    </TouchButton>
    <div class="flex flex-wrap gap-2">
      <Button variant="outline" class="h-[48px] flex-1 text-[14px]" disabled={lines.length === 0} onclick={() => (confirmClear = true)}>{m.clear}</Button>
      {#each actions as action (action.id)}
        <Button variant="outline" class="h-[48px] flex-1 text-[14px]" disabled={action.disabled} onclick={action.onselect}>{action.label}</Button>
      {/each}
    </div>
  </div>
</section>

<Dialog.Root bind:open={confirmClear}>
  <Dialog.Content showCloseButton={false}>
    <Dialog.Header>
      <Dialog.Title>{m.clearTitle}</Dialog.Title>
      <Dialog.Description>{m.clearBody}</Dialog.Description>
    </Dialog.Header>
    <Dialog.Footer>
      <Button variant="outline" class="h-[48px]" onclick={() => (confirmClear = false)}>{m.keep}</Button>
      <Button
        variant="destructive"
        class="h-[48px]"
        onclick={() => {
          confirmClear = false;
          onclear();
        }}
      >{m.clearConfirm}</Button>
    </Dialog.Footer>
  </Dialog.Content>
</Dialog.Root>
