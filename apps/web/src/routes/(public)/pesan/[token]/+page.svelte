<script lang="ts">
// Order from the table (MOD-04): menu, a few taps, "Kirim pesanan", then "Menunggu konfirmasi kasir" that follows
// the cashier's decision. No account, no cookie. Every price shown is the catalog's; the order sent carries none.
import { formatIDR } from "@pos/ui";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import ClockIcon from "phosphor-svelte/lib/Clock";
import ForkKnifeIcon from "phosphor-svelte/lib/ForkKnife";
import WarningCircleIcon from "phosphor-svelte/lib/WarningCircle";
import { onDestroy, onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import {
  addLine,
  type CartLine,
  inCategory,
  type MenuProduct,
  subtotal,
  totalQty,
} from "#lib/qr-order/cart.js";
import CartSheet from "#lib/qr-order/cart-sheet.svelte";
import ItemSheet from "#lib/qr-order/item-sheet.svelte";
import QrCode from "#lib/qr-order/qr-code.svelte";
import {
  loadStatus,
  type MenuLoad,
  nextPollDelay,
  type Placed,
  POLL_GIVE_UP_MS,
  type SubmitResult,
  sendOrder,
  simulatePay,
} from "#lib/qr-order/view.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import type { PageProps } from "./$types";

let { data }: PageProps = $props();
const m = messages.qrOrder.guest;
const mc = messages.qrOrder.cart;
const ms = messages.qrOrder.status;
const mi = messages.qrOrder.item;

let result = $state<MenuLoad | null>(null);
$effect(() => {
  let live = true;
  result = null;
  data.result.then((r) => {
    if (live) result = r;
  });
  return () => {
    live = false;
  };
});
const menu = $derived(result?.kind === "ok" ? result.menu : null);

let category = $state<string | null | "all">("all");
let lines = $state<CartLine[]>([]);
let name = $state("");
let note = $state("");
let pick = $state<MenuProduct | null>(null);
let itemOpen = $state(false);
let cartOpen = $state(false);
let busy = $state(false);
let problem = $state<string | null>(null);
let limit = $state<string | null>(null);
// The id of the order being sent: made once and reused by every retry, so a lost answer never makes two orders.
let sendId = $state<string | null>(null);
let placed = $state<Placed | null>(null);
let timer: ReturnType<typeof setTimeout> | undefined;
let failures = 0;
let pollingSince = 0;
// True once the automatic updates gave up (10 minutes, or the server keeps saying no): a button asks again.
let stale = $state(false);
let slow = $state(false);

const storeKey = $derived(`qr-order:${data.token}`);
const tabs = $derived.by(() => {
  if (!menu) return [] as { id: string | null; name: string }[];
  const out: { id: string | null; name: string }[] = menu.categories
    .filter((c) => inCategory(menu, c.id).length > 0)
    .map((c) => ({ id: c.id, name: c.name }));
  if (inCategory(menu, null).length > 0) out.push({ id: null, name: m.otherCategory });
  return out;
});
const shown = $derived.by(() => {
  if (!menu) return [] as MenuProduct[];
  if (category === "all") return menu.products;
  return inCategory(menu, category);
});
const lowest = (p: MenuProduct) => Math.min(...p.variants.map((v) => v.price));
const simple = (p: MenuProduct) =>
  p.variants.length === 1 &&
  p.modifier_groups.every((g) => g.min_select === 0) &&
  p.modifier_groups.length === 0;

function tap(p: MenuProduct) {
  limit = null;
  if (simple(p)) {
    const v = p.variants[0];
    if (!v) return;
    add({
      key: `${v.id}||`,
      product_id: p.id,
      product_name: p.name,
      variant_id: v.id,
      variant_name: v.name,
      unit_price: v.price,
      modifier_ids: [],
      modifier_names: [],
      modifiers_total: 0,
      qty: 1,
      note: "",
    });
    return;
  }
  pick = p;
  itemOpen = true;
}

function add(line: CartLine) {
  const r = addLine(lines, line);
  lines = r.lines;
  limit =
    r.result === "too_many_lines" ? mi.limitLines : r.result === "too_many_items" ? mi.limitItems : null;
}

function problemText(r: SubmitResult): string | null {
  switch (r.kind) {
    case "closed":
      return mc.closed;
    case "pending_limit":
      return mc.pendingLimit;
    case "not_found":
      return mc.notFound;
    case "expired":
      return mc.expired;
    case "pay_unavailable":
      return mc.payUnavailable;
    case "invalid":
      return mc.invalid;
    case "rate_limited":
      return mc.rateLimited;
    case "error":
      return mc.error;
    default:
      return null;
  }
}

async function send() {
  if (busy || lines.length === 0) return;
  busy = true;
  problem = null;
  sendId ??= uuidv7();
  const r = await sendOrder(data.client, data.token, sendId, lines, name, note);
  busy = false;
  if (r.kind !== "ok") {
    problem = problemText(r);
    return;
  }
  placed = r.order;
  try {
    sessionStorage.setItem(storeKey, r.order.id);
  } catch {
    // A private tab without storage: the status screen still works until the page is closed.
  }
  cartOpen = false;
  startPolling();
}

async function refresh(): Promise<void> {
  if (!placed) return;
  const next = await loadStatus(data.client, data.token, placed.id);
  if (next.kind === "ok") {
    failures = 0;
    slow = false;
    placed = next.order;
  } else {
    // Not silent: the guest is told updates are slower, and the pace backs off (a 429 says when to return).
    failures += 1;
    slow = true;
    retryAfter = next.kind === "rate_limited" ? next.retryAfter : null;
  }
  if (placed?.status !== "pending") return stopPolling();
  schedule();
}

let retryAfter: number | null = null;
let simulating = $state(false);

/** The mock provider's button: pays the QRIS through the signed webhook path, then shows what the server says. */
async function simulate(): Promise<void> {
  if (!placed || simulating) return;
  simulating = true;
  const next = await simulatePay(data.client, data.token, placed.id);
  simulating = false;
  if (next.kind === "ok") {
    placed = next.order;
    if (placed.status !== "pending") stopPolling();
  }
}

function schedule(): void {
  if (timer) clearTimeout(timer);
  if (Date.now() - pollingSince > POLL_GIVE_UP_MS) {
    stale = true;
    timer = undefined;
    return;
  }
  timer = setTimeout(() => void refresh(), nextPollDelay(failures, retryAfter));
}

function startPolling(): void {
  stopPolling();
  failures = 0;
  retryAfter = null;
  slow = false;
  stale = false;
  pollingSince = Date.now();
  schedule();
}

/** "Perbarui": one more look, and automatic updates start again. */
function refreshNow(): void {
  startPolling();
  void refresh();
}

function stopPolling(): void {
  if (timer) clearTimeout(timer);
  timer = undefined;
}

function again() {
  stopPolling();
  try {
    sessionStorage.removeItem(storeKey);
  } catch {
    // nothing stored
  }
  placed = null;
  lines = [];
  note = "";
  sendId = null;
  problem = null;
}

onMount(async () => {
  let saved: string | null = null;
  try {
    saved = sessionStorage.getItem(storeKey);
  } catch {
    saved = null;
  }
  if (!saved) return;
  const back = await loadStatus(data.client, data.token, saved);
  if (back.kind === "ok") {
    placed = back.order;
    if (back.order.status === "pending") startPolling();
  }
});
onDestroy(stopPolling);
</script>

<svelte:head>
  <title>{menu ? fill(m.pageTitle, { table: menu.table_name }) : m.fallbackTitle}</title>
  <meta name="robots" content="noindex, nofollow" />
  <meta name="referrer" content="no-referrer" />
</svelte:head>

<main class="grid gap-4 pb-24" data-testid="qr-order">
  {#if result === null}
    <div class="grid gap-3" role="status" aria-busy="true" aria-label={m.loading} data-testid="qr-loading">
      <Skeleton class="h-7 w-48" />
      <Skeleton class="h-16 w-full" />
      <Skeleton class="h-16 w-full" />
      <span class="sr-only">{m.loading}</span>
    </div>
  {:else if result.kind === "not_found"}
    <EmptyState icon={ForkKnifeIcon} title={m.notFoundTitle} description={m.notFound} testid="qr-not-found" />
  {:else if result.kind === "expired"}
    <EmptyState icon={ClockIcon} title={m.expiredTitle} description={m.expired} testid="qr-expired" />
  {:else if result.kind === "rate_limited"}
    <EmptyState icon={WarningCircleIcon} title={m.rateLimitedTitle} description={m.rateLimited} testid="qr-rate-limited" />
  {:else if result.kind === "error"}
    <EmptyState icon={WarningCircleIcon} title={m.errorTitle} description={m.error} testid="qr-error">
      {#snippet action()}<Button variant="outline" onclick={() => location.reload()}>{m.retry}</Button>{/snippet}
    </EmptyState>
  {:else if menu}
    <header class="grid gap-1">
      <p class="text-[13px] text-foreground-2">{menu.business_name}</p>
      <h1 class="text-[22px] font-semibold">{fill(m.at, { outlet: menu.outlet_name, table: menu.table_name })}</h1>
    </header>

    {#if placed}
      <section class="grid gap-3 rounded-xl border border-border bg-card p-4" aria-live="polite" data-testid="qr-status">
        <div class="flex items-center gap-2">
          {#if placed.status === "pending"}<ClockIcon class="size-5 text-muted-foreground" aria-hidden="true" />{/if}
          <h2 class="text-[17px] font-semibold" data-testid="qr-status-title">
            {#if placed.payment?.status === "awaiting" && placed.status === "pending"}{ms.payTitle}
            {:else if placed.payment?.status === "paid" && placed.status === "pending"}{ms.paidTitle}
            {:else}{placed.status === "pending" ? ms.pendingTitle : placed.status === "accepted" ? ms.acceptedTitle : ms.rejectedTitle}{/if}
          </h2>
          <Badge variant={placed.status === "rejected" ? "destructive" : "secondary"}>{placed.status}</Badge>
        </div>
        <p class="text-[14px] text-foreground-2">
          {#if placed.payment?.status === "awaiting" && placed.status === "pending"}{ms.payLead}
          {:else if placed.payment?.status === "paid" && placed.status === "pending"}{ms.paid}
          {:else if placed.payment && placed.status === "accepted"}{ms.paidAccepted}
          {:else}{placed.status === "pending" ? ms.pending : placed.status === "accepted" ? ms.accepted : ms.rejected}{/if}
        </p>
        {#if placed.payment?.status === "awaiting" && placed.status === "pending"}
          <div class="grid justify-items-center gap-2" data-testid="qr-pay">
            {#if placed.payment.qr_payload}
              <QrCode url={placed.payment.qr_payload} label={placed.table_name} alt={ms.payAlt} class="size-56 rounded-lg border border-border" />
            {/if}
            {#if placed.payment.expires_at}
              <p class="text-[12px] text-muted-foreground">{fill(ms.payExpires, { time: new Date(placed.payment.expires_at).toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit" }) })}</p>
            {/if}
            {#if placed.payment.simulator}
              <p class="text-[12px] text-warning-text" data-testid="qr-test-mode">{ms.testMode}</p>
              <Button variant="outline" class="h-11" disabled={simulating} onclick={simulate} data-testid="qr-simulate">{simulating ? ms.simulating : ms.simulate}</Button>
            {/if}
          </div>
        {/if}
        {#if placed.status === "rejected" && placed.reason}<p class="text-[14px]">{fill(ms.reason, { reason: placed.reason })}</p>{/if}
        <ul class="grid gap-1 border-t border-border pt-2 text-[14px]">
          {#each placed.lines as l, i (i)}
            <li class="flex justify-between gap-3">
              <span>{l.qty} × {l.name}{l.variant ? ` · ${l.variant}` : ""}{l.modifiers.length ? ` (${l.modifiers.join(", ")})` : ""}</span>
              <span class="num">{formatIDR(l.amount)}</span>
            </li>
          {/each}
        </ul>
        {#if placed.payment}
          <dl class="grid gap-1 text-[14px]" data-testid="qr-pay-breakdown">
            <div class="flex justify-between"><dt>{ms.total}</dt><dd class="num">{formatIDR(placed.subtotal)}</dd></div>
            {#if placed.payment.service_charge !== 0}<div class="flex justify-between"><dt>{ms.payService}</dt><dd class="num">{formatIDR(placed.payment.service_charge)}</dd></div>{/if}
            {#if placed.payment.tax !== 0}<div class="flex justify-between"><dt>{ms.payTax}</dt><dd class="num">{formatIDR(placed.payment.tax)}</dd></div>{/if}
            {#if placed.payment.rounding !== 0}<div class="flex justify-between"><dt>{ms.payRounding}</dt><dd class="num">{formatIDR(placed.payment.rounding)}</dd></div>{/if}
          </dl>
          <p class="flex justify-between text-[15px] font-semibold"><span>{ms.payTotal}</span><span class="num" data-testid="qr-pay-total">{formatIDR(placed.payment.total)}</span></p>
        {:else}
          <p class="flex justify-between text-[15px] font-semibold"><span>{ms.total}</span><span class="num">{formatIDR(placed.subtotal)}</span></p>
        {/if}
        {#if placed.status === "pending" && (slow || stale)}
          <p class="text-[13px] text-warning-text" role="status" data-testid="qr-slow">{stale ? ms.stale : ms.slow}</p>
          <Button variant="outline" class="h-11" onclick={refreshNow} data-testid="qr-refresh">{ms.refresh}</Button>
        {/if}
        {#if placed.status !== "pending"}
          <Button class="h-12" onclick={again} data-testid="qr-again">{ms.again}</Button>
        {/if}
      </section>
    {:else if !menu.accepting}
      <EmptyState icon={ForkKnifeIcon} title={m.closedTitle} description={m.closed} testid="qr-closed" />
    {:else}
      <p class="text-[14px] text-foreground-2">{menu.pay_mode === "now" ? m.payNowLead : m.lead}</p>
      {#if tabs.length > 1}
        <div class="-mx-1 flex gap-2 overflow-x-auto px-1 pb-1" role="tablist" aria-label="Kategori">
          <Button variant={category === "all" ? "default" : "outline"} size="sm" class="shrink-0" onclick={() => (category = "all")}>{m.all}</Button>
          {#each tabs as t (t.id ?? "none")}
            <Button variant={category === t.id ? "default" : "outline"} size="sm" class="shrink-0" onclick={() => (category = t.id)}>{t.name}</Button>
          {/each}
        </div>
      {/if}
      {#if shown.length === 0}
        <p class="text-[14px] text-foreground-2">{m.empty}</p>
      {:else}
        <ul class="grid gap-2" data-testid="qr-menu">
          {#each shown as p (p.id)}
            <li>
              <button type="button" class="flex min-h-[64px] w-full items-center justify-between gap-3 rounded-lg border border-border bg-card px-4 py-2 text-start hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring" onclick={() => tap(p)} data-testid="qr-product">
                <span class="grid min-w-0 gap-0.5">
                  <span class="truncate text-[15px] font-medium">{p.name}</span>
                  <span class="num text-[14px] text-foreground-2">{p.variants.length > 1 ? fill(m.from, { price: formatIDR(lowest(p)) }) : formatIDR(lowest(p))}</span>
                </span>
                <span class="shrink-0 rounded-md bg-secondary px-3 py-1.5 text-[13px] font-semibold">{m.add}</span>
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      {#if limit}<p class="text-[13px] text-destructive" role="alert">{limit}</p>{/if}
    {/if}
  {/if}
</main>

{#if menu && menu.accepting && !placed && lines.length > 0}
  <div class="fixed inset-x-0 bottom-0 border-t border-border bg-background p-3">
    <Button class="mx-auto flex h-14 w-full max-w-2xl justify-between px-4 text-[15px]" onclick={() => (cartOpen = true)} data-testid="qr-open-cart">
      <span>{m.viewOrder} · {fill(m.itemsLabel, { count: String(totalQty(lines)) })}</span>
      <span class="num">{formatIDR(subtotal(lines))}</span>
    </Button>
  </div>
{/if}

{#if pick}
  <ItemSheet product={pick} bind:open={itemOpen} onadd={add} />
{/if}
{#if menu}
  <CartSheet bind:open={cartOpen} bind:lines bind:name bind:note table={menu.table_name} {busy} {problem} payNow={menu.pay_mode === "now"} onsend={send} />
{/if}
