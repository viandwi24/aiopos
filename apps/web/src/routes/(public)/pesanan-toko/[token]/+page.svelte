<script lang="ts">
// Tracking of one online shop order: status, QRIS to pay, courier and tracking number. No account: the token in the address
// is the key. The page asks again every few seconds while something can still change, and backs off when asked to.
import { formatIDR } from "@pos/ui";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { onDestroy } from "svelte";
import { messages } from "#lib";
import { fill } from "#lib/catalog/text.js";
import QrCode from "#lib/qr-order/qr-code.svelte";
import { storeProblemText, type Tracking } from "#lib/storefront/api.js";
import type { PageProps } from "./$types";

let { data }: PageProps = $props();
const m = messages.storefront.track;
const ms = messages.storefront.status;
const mp = messages.storefront.pay;
const mps = messages.storefront.payStatus;

let order = $state<Tracking | null>(null);
let phase = $state<"loading" | "ok" | "notfound" | "error">("loading");
let note = $state<string | null>(null);
let timer: ReturnType<typeof setTimeout> | undefined;
let wait = 5000;

const FINAL = ["completed", "cancelled", "returned"];

function apply(r: Awaited<typeof data.result>) {
  if (r.ok) {
    order = r.data;
    phase = "ok";
    note = null;
    wait = 5000;
  } else if (r.problem.status === 404 && phase !== "ok") phase = "notfound";
  else {
    note = storeProblemText(r.problem);
    wait = Math.min(60000, (r.problem.retryAfter ?? 0) * 1000 || wait * 2);
    if (phase === "loading") phase = "error";
  }
}

function schedule() {
  clearTimeout(timer);
  if (phase === "notfound" || (order && FINAL.includes(order.status))) return;
  timer = setTimeout(refresh, wait);
}

async function refresh() {
  apply(await data.api.track(data.token));
  schedule();
}

$effect(() => {
  let live = true;
  data.result.then((r) => {
    if (!live) return;
    apply(r);
    schedule();
  });
  return () => {
    live = false;
  };
});
onDestroy(() => clearTimeout(timer));

let simulating = $state(false);
async function simulate() {
  if (simulating) return;
  simulating = true;
  const r = await data.api.simulatePay(data.token);
  simulating = false;
  if (r.ok) {
    order = r.data;
    schedule();
  } else note = storeProblemText(r.problem);
}
const hhmm = (iso: string) =>
  new Date(iso).toLocaleString("id-ID", {
    day: "numeric",
    month: "short",
    hour: "2-digit",
    minute: "2-digit",
  });
</script>

<svelte:head><title>{order ? fill(m.title, { code: order.code }) : m.title.replace("{code}", "")}</title></svelte:head>

{#if phase === "loading"}
  <Skeleton class="h-40 w-full" />
{:else if phase === "notfound"}
  <p class="py-10 text-center text-foreground-2" data-testid="track-notfound">{m.notFound}</p>
{:else if phase === "error" || !order}
  <p class="py-10 text-center text-foreground-2" data-testid="track-error">{note}</p>
{:else}
  <main class="grid gap-5" data-testid="track">
    <header class="grid gap-1">
      <p class="text-[13px] text-muted-foreground">{order.shop_name}</p>
      <h1 class="text-[24px] font-medium tracking-[-0.5px]">{fill(m.title, { code: order.code })}</h1>
      <p class="text-[14px] text-foreground-2">{m.lead}</p>
      <div class="flex flex-wrap gap-2"><Badge data-testid="track-status">{ms[order.status as keyof typeof ms] ?? order.status}</Badge><Badge variant="secondary">{mps[order.payment.status as keyof typeof mps]}</Badge></div>
    </header>
    {#if note}<p class="text-[13px] text-muted-foreground" role="status">{note}</p>{/if}

    {#if order.payment.method === "qris" && order.payment.status === "awaiting"}
      <section class="grid justify-items-center gap-3 rounded-lg border border-border bg-card p-4" data-testid="track-qris">
        <h2 class="text-[16px] font-semibold">{m.payNow}</h2>
        {#if order.payment.qr_payload}
          <QrCode url={order.payment.qr_payload} label={m.payNow} />
          <p class="text-[13px] text-foreground-2">{m.scan}</p>
          {#if order.payment.expires_at}<p class="text-[12px] text-muted-foreground">{fill(m.expires, { time: hhmm(order.payment.expires_at) })}</p>{/if}
        {/if}
        <p class="num text-[18px] font-semibold">{formatIDR(order.goods_total)}</p>
        {#if order.payment.simulator}
          <p class="text-[12px] text-muted-foreground">{m.testMode}</p>
          <Button variant="outline" class="h-12" disabled={simulating} data-testid="track-simulate" onclick={simulate}>{m.simulate}</Button>
        {/if}
      </section>
    {:else if order.payment.method === "transfer" && order.payment.status !== "paid" && order.payment.transfer_info}
      <section class="rounded-lg border border-border bg-card p-4 text-[14px]"><p class="font-medium">{order.payment.transfer_info}</p><p class="text-foreground-2">{m.transfer}</p></section>
    {/if}

    <section class="grid gap-2 rounded-lg border border-border bg-card p-4">
      <h2 class="text-[15px] font-semibold">{m.items}</h2>
      <ul class="grid gap-1 text-[14px]">
        {#each order.lines as l (l.variant_id)}
          <li class="flex justify-between gap-2"><span>{l.qty} × {l.name}{l.variant ? ` · ${l.variant}` : ""}</span><span class="num">{formatIDR(l.amount)}</span></li>
        {/each}
      </ul>
      <div class="flex justify-between text-[14px]"><span>{messages.storefront.shop.shipping}</span><span class="num">{formatIDR(order.shipping_fee)}</span></div>
      <div class="flex justify-between text-[16px] font-semibold"><span>{messages.storefront.shop.total}</span><span class="num">{formatIDR(order.total)}</span></div>
      <p class="text-[13px] text-muted-foreground">{messages.storefront.fulfill[order.fulfillment as keyof typeof messages.storefront.fulfill]} · {mp[order.payment.method as keyof typeof mp]}</p>
    </section>

    {#if order.courier_name}
      <section class="grid gap-1 rounded-lg border border-border bg-card p-4 text-[14px]">
        <p><span class="font-medium">{m.courier}:</span> {order.courier_name}</p>
        {#if order.tracking_no}<p><span class="font-medium">{m.tracking}:</span> <span data-testid="track-no">{order.tracking_no}</span></p>{/if}
      </section>
    {/if}

    <section class="grid gap-2">
      <h2 class="text-[15px] font-semibold">{m.history}</h2>
      <ol class="grid gap-1 text-[14px]">
        {#each [...order.steps].reverse() as s}
          <li class="flex justify-between gap-2"><span>{ms[s.status as keyof typeof ms] ?? s.status}</span><span class="text-muted-foreground">{hhmm(s.at)}</span></li>
        {/each}
      </ol>
    </section>
    <Button variant="ghost" class="h-11" onclick={refresh}>{m.refresh}</Button>
  </main>
{/if}
