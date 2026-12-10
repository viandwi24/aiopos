<script lang="ts">
// The public online shop (PAR-18): catalog, cart, shipping options, a few fields, "Pesan sekarang". Every price shown is the
// server's; the order sent carries no price. The order id and the tracking token are made here once and reused by every
// retry, so a lost answer never makes two orders.
import { formatIDR } from "@pos/ui";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { messages } from "#lib";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import {
  type Line,
  newToken,
  type Shop,
  type ShopOption,
  type ShopQuote,
  storeProblemText,
} from "#lib/storefront/api.js";
import { mapUrl } from "#lib/storefront/map.js";
import { PUBLIC_API_URL } from "$app/env/public";
import { goto } from "$app/navigation";
import type { PageProps } from "./$types";

let { data }: PageProps = $props();
const m = messages.storefront.shop;
const mp = messages.storefront.pay;

let shop = $state<Shop | null>(null);
let phase = $state<"loading" | "ok" | "notfound" | "error">("loading");
$effect(() => {
  let live = true;
  data.result.then((r) => {
    if (!live) return;
    if (r.ok) {
      shop = r.data;
      phase = "ok";
    } else phase = r.problem.status === 404 ? "notfound" : "error";
  });
  return () => {
    live = false;
  };
});

let cart = $state<Record<string, number>>({});
let city = $state("");
let optionKey = $state("");
let quote = $state<ShopQuote | null>(null);
let quoteError = $state<string | null>(null);
let recipient = $state("");
let phone = $state("");
let address = $state("");
let note = $state("");
let payMethod = $state<"qris" | "transfer" | "cod" | "">("");
let busy = $state(false);
let problem = $state<string | null>(null);
let orderId: string | null = null;
let token: string | null = null;

const lines = $derived<Line[]>(
  Object.entries(cart)
    .filter(([, q]) => (q as number) > 0)
    .map(([variant_id, qty]) => ({ variant_id, qty: qty as number })),
);
const itemCount = $derived(lines.reduce((n, l) => n + l.qty, 0));
const keyOf = (o: ShopOption) => `${o.fulfillment}|${o.code}`;
const chosen = $derived(quote?.options.find((o) => keyOf(o) === optionKey) ?? null);
const needsAddress = $derived(chosen !== null && chosen.fulfillment !== "pickup");
const methods = $derived.by(() => {
  const out: ("qris" | "transfer" | "cod")[] = [];
  if (shop?.methods.pay_qris) out.push("qris");
  if (shop?.methods.pay_transfer) out.push("transfer");
  if (shop?.methods.pay_cod) out.push("cod");
  return out;
});

function change(variantId: string, delta: number) {
  const next = Math.max(0, Math.min(99, (cart[variantId] ?? 0) + delta));
  cart = { ...cart, [variantId]: next };
  problem = null;
}

// The quote follows the cart, the city and the chosen option. A newer request wins.
let seq = 0;
$effect(() => {
  const ls = lines;
  const c = city.trim();
  const key = optionKey;
  if (!shop || ls.length === 0) {
    quote = null;
    return;
  }
  const mine = ++seq;
  const [fulfillment, service] = key ? key.split("|") : [undefined, undefined];
  void data.api
    .quote(data.slug, {
      lines: ls,
      ...(fulfillment ? { fulfillment: fulfillment as ShopOption["fulfillment"] } : {}),
      ...(service && fulfillment === "courier" ? { service } : {}),
      ...(c ? { city: c } : {}),
    })
    .then((r) => {
      if (mine !== seq) return;
      if (r.ok) {
        quote = r.data;
        quoteError = null;
        if (key && !r.data.options.some((o) => keyOf(o) === key)) optionKey = "";
      } else {
        quoteError = storeProblemText(r.problem);
      }
    });
});

function check(): string | null {
  if (lines.length === 0) return m.cartEmpty;
  if (!chosen) return m.pickOption;
  if (!recipient.trim()) return m.needName;
  if (!phone.trim()) return m.needPhone;
  if (needsAddress && (!address.trim() || !city.trim())) return m.needAddress;
  if (!payMethod) return m.payMethod;
  return null;
}

async function place() {
  if (busy) return;
  const bad = check();
  if (bad) {
    problem = bad;
    return;
  }
  if (!chosen || !payMethod) return;
  busy = true;
  problem = null;
  orderId ??= uuidv7();
  token ??= newToken();
  const r = await data.api.place(data.slug, {
    id: orderId,
    token,
    lines,
    fulfillment: chosen.fulfillment,
    ...(chosen.fulfillment === "courier" ? { service: chosen.code } : {}),
    pay_method: payMethod,
    recipient: recipient.trim(),
    ...(phone.trim() ? { phone: phone.trim() } : {}),
    ...(address.trim() ? { address: address.trim() } : {}),
    ...(city.trim() ? { city: city.trim() } : {}),
    ...(note.trim() ? { note: note.trim() } : {}),
  });
  busy = false;
  if (!r.ok) {
    problem = storeProblemText(r.problem as ApiProblem);
    // A refusal the server keeps under this id: a changed order needs a new one.
    if (r.problem.status >= 400 && r.problem.status < 500 && r.problem.status !== 429) {
      orderId = null;
      token = null;
    }
    return;
  }
  await goto(`/pesanan-toko/${token}`);
}
</script>

<svelte:head><title>{shop ? fill(m.pageTitle, { name: shop.name }) : m.loading}</title></svelte:head>

{#if phase === "loading"}
  <div class="grid gap-3" data-testid="shop-loading"><Skeleton class="h-10 w-2/3" /><Skeleton class="h-32 w-full" /><Skeleton class="h-32 w-full" /></div>
{:else if phase === "notfound"}
  <section class="py-10 text-center" data-testid="shop-notfound"><h1 class="text-[22px] font-medium">{m.notFoundTitle}</h1><p class="mt-2 text-foreground-2">{m.notFound}</p></section>
{:else if phase === "error" || !shop}
  <section class="py-10 text-center" data-testid="shop-error"><h1 class="text-[22px] font-medium">{m.errorTitle}</h1><p class="mt-2 text-foreground-2">{m.error}</p></section>
{:else}
  <main class="grid gap-6 pb-24" data-testid="shop">
    <header class="grid gap-1">
      <h1 class="text-[26px] font-medium tracking-[-0.6px]">{shop.name}</h1>
      {#if shop.tagline}<p class="text-[14px] text-foreground-2">{shop.tagline}</p>{/if}
      {#if shop.description}<p class="text-[14px]">{shop.description}</p>{/if}
      {#if shop.opens_text}<p class="text-[13px] text-muted-foreground">{shop.opens_text}</p>{/if}
      {#if shop.address || (shop.latitude != null && shop.longitude != null)}
        <p class="text-[13px] text-foreground-2" data-testid="shop-address">
          {#if shop.address}<span>{m.storeAddress}: {shop.address}</span>{/if}
          {#if shop.latitude != null && shop.longitude != null}
            <a class="ml-1 underline" href={mapUrl(shop.latitude, shop.longitude)} target="_blank" rel="noopener noreferrer" data-testid="shop-map">{m.openMap}</a>
          {/if}
        </p>
      {/if}
      {#if !shop.accepting}
        <p class="rounded-lg border border-border bg-muted px-3 py-2 text-[14px]" data-testid="shop-closed"><strong>{m.closedTitle}.</strong> {m.closed}</p>
      {/if}
    </header>

    <ul class="grid gap-3" data-testid="shop-products">
      {#each shop.products as p (p.id)}
        <li class="grid gap-2 rounded-lg border border-border bg-card p-3">
          <div class="flex items-start gap-3">
            {#if p.photo_url}
              <img src={`${PUBLIC_API_URL}${p.photo_url}`} alt={fill(m.photoAlt, { name: p.name })} width="96" height="96" loading="lazy" decoding="async"
                class="size-24 shrink-0 rounded-md bg-muted object-cover" referrerpolicy="no-referrer" data-testid="shop-photo" />
            {/if}
            <div class="min-w-0">
              <h2 class="text-[15px] font-semibold">{p.name}</h2>
              {#if p.description}<p class="text-[13px] text-foreground-2">{p.description}</p>{/if}
            </div>
          </div>
          <ul class="grid gap-2">
            {#each p.variants as v (v.id)}
              <li class="flex items-center justify-between gap-3">
                <span class="text-[14px]">{v.name || p.name} · <span class="num">{formatIDR(v.price)}</span></span>
                {#if !v.in_stock}
                  <Badge variant="secondary">{m.soldOut}</Badge>
                {:else if (cart[v.id] ?? 0) > 0}
                  <span class="flex items-center gap-2">
                    <Button variant="outline" class="size-10" aria-label="-" onclick={() => change(v.id, -1)}>−</Button>
                    <span class="num w-6 text-center" data-testid="shop-qty">{cart[v.id]}</span>
                    <Button variant="outline" class="size-10" aria-label="+" disabled={!shop.accepting} onclick={() => change(v.id, 1)}>+</Button>
                  </span>
                {:else}
                  <Button variant="outline" class="h-10" disabled={!shop.accepting} data-testid="shop-add" onclick={() => change(v.id, 1)}>{m.add}</Button>
                {/if}
              </li>
            {/each}
          </ul>
        </li>
      {/each}
    </ul>

    {#if itemCount > 0 && shop.accepting}
      <section class="grid gap-4 rounded-lg border border-border bg-card p-4" data-testid="shop-checkout">
        <h2 class="text-[16px] font-semibold">{m.cart} ({itemCount})</h2>
        {#if quote}
          <ul class="grid gap-1 text-[14px]">
            {#each quote.lines as l (l.variant_id)}
              <li class="flex justify-between gap-2"><span>{l.qty} × {l.name}{l.variant ? ` · ${l.variant}` : ""}</span><span class="num">{formatIDR(l.amount)}</span></li>
            {/each}
          </ul>
        {/if}
        {#if quoteError}<p class="text-[13px] text-destructive" role="alert">{quoteError}</p>{/if}

        <div class="grid gap-2">
          <label for="shop-city" class="text-[14px] font-medium">{m.city}</label>
          <input id="shop-city" class="h-11 rounded-md border border-border bg-background px-3" bind:value={city} autocomplete="address-level2" />
        </div>

        <fieldset class="grid gap-2">
          <legend class="text-[14px] font-medium">{m.fulfillment}</legend>
          {#each quote?.options ?? [] as o (keyOf(o))}
            <label class="flex items-center justify-between gap-2 rounded-md border border-border px-3 py-2 text-[14px]">
              <span class="flex items-center gap-2">
                <input type="radio" name="option" value={keyOf(o)} bind:group={optionKey} />
                {o.name}{o.eta_days ? ` · ${fill(m.eta, { days: o.eta_days })}` : ""}
              </span>
              <span class="num">{formatIDR(o.fee)}</span>
            </label>
          {/each}
          {#if quote?.options.some((o) => o.sample)}<p class="text-[12px] text-muted-foreground" data-testid="shop-sample">{m.sampleNote}</p>{/if}
        </fieldset>

        {#if quote}
          <dl class="grid gap-1 text-[14px]">
            <div class="flex justify-between"><dt>{m.subtotal}</dt><dd class="num">{formatIDR(quote.subtotal)}</dd></div>
            {#if quote.tax > 0}<div class="flex justify-between"><dt>{m.tax}</dt><dd class="num">{formatIDR(quote.tax)}</dd></div>{/if}
            <div class="flex justify-between"><dt>{m.goods}</dt><dd class="num">{formatIDR(quote.goods_total)}</dd></div>
            <div class="flex justify-between"><dt>{m.shipping}</dt><dd class="num">{formatIDR(chosen ? quote.shipping_fee : 0)}</dd></div>
            <div class="flex justify-between text-[16px] font-semibold"><dt>{m.total}</dt><dd class="num" data-testid="shop-total">{formatIDR(quote.goods_total + (chosen ? quote.shipping_fee : 0))}</dd></div>
          </dl>
        {/if}

        <div class="grid gap-2">
          <label for="shop-name" class="text-[14px] font-medium">{m.recipient}</label>
          <input id="shop-name" class="h-11 rounded-md border border-border bg-background px-3" bind:value={recipient} autocomplete="name" maxlength="100" />
          <label for="shop-phone" class="text-[14px] font-medium">{m.phone}</label>
          <input id="shop-phone" type="tel" class="h-11 rounded-md border border-border bg-background px-3" bind:value={phone} autocomplete="tel" maxlength="20" />
          {#if needsAddress}
            <label for="shop-address" class="text-[14px] font-medium">{m.address}</label>
            <textarea id="shop-address" class="min-h-20 rounded-md border border-border bg-background px-3 py-2" bind:value={address} autocomplete="street-address" maxlength="300"></textarea>
          {/if}
          <label for="shop-note" class="text-[14px] font-medium">{m.note}</label>
          <input id="shop-note" class="h-11 rounded-md border border-border bg-background px-3" bind:value={note} maxlength="200" />
        </div>

        <fieldset class="grid gap-2">
          <legend class="text-[14px] font-medium">{m.payMethod}</legend>
          {#each methods as k (k)}
            <label class="flex items-center gap-2 rounded-md border border-border px-3 py-2 text-[14px]">
              <input type="radio" name="pay" value={k} bind:group={payMethod} />{mp[k]}
            </label>
          {/each}
          {#if payMethod === "transfer" && shop.methods.transfer_info}<p class="text-[13px] text-foreground-2">{fill(m.transferInfo, { info: shop.methods.transfer_info })}</p>{/if}
        </fieldset>

        <p class="text-[12px] text-muted-foreground">{m.privacy}</p>
        {#if problem}<p class="text-[14px] text-destructive" role="alert" data-testid="shop-problem">{problem}</p>{/if}
        <Button class="h-[52px]" disabled={busy} data-testid="shop-place" onclick={place}>{busy ? m.placing : m.place}</Button>
      </section>
    {/if}
  </main>
{/if}
