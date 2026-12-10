<script lang="ts">
// The kiosk's screen (PKG-02, DESIGN.md section 5 "Kiosk", portrait 900x1220): welcome, menu with categories and
// a product grid, the cart below, and "Pesanan terkirim" with the number. Big targets (52 px and up). It shows
// prices from the local catalog and a subtotal from `computeOrder`; what is charged is priced by the server, and
// payment happens at the counter. All state and the sending live in the route; this only draws.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { fill } from "#lib";
import { peran } from "#lib/messages/peran.js";
import { filterProducts, startingPrice } from "../cashier/catalog";
import OptionsDialog from "../cashier/components/options-dialog.svelte";
import { hasOptions, productGroups, toLineModifiers } from "../cashier/modifiers";
import type { Catalog, CatalogProduct } from "../cashier/types";
import { add, change, count, type KioskCart, remove, subtotal } from "./kiosk";

const m = peran.kiosk;

interface Props {
  catalog: Catalog;
  cart: KioskCart;
  phase: "welcome" | "menu" | "waiting" | "done";
  /** Why the last order was not taken, in words (or null). */
  notice: string | null;
  /** The module that receives the orders is on: without it the send button is off. */
  canSend: boolean;
  /** Waiting has gone on long: ask the customer to call staff. */
  slow: boolean;
  /** The number shown after sending. */
  label: string;
  sending: boolean;
  online: boolean;
  /** Any touch: the idle timer starts again. */
  ontouch: () => void;
  onstart: () => void;
  oncart: (next: KioskCart) => void;
  onsend: () => void;
  onagain: () => void;
  onstaff: () => void;
}

let {
  catalog,
  cart,
  phase,
  notice,
  canSend,
  slow,
  label,
  sending,
  online,
  ontouch,
  onstart,
  oncart,
  onsend,
  onagain,
  onstaff,
}: Props = $props();

let categoryId = $state<string | null>(null);
let choosing = $state<CatalogProduct | null>(null);

const products = $derived(filterProducts(catalog.products, categoryId, ""));
const total = $derived(subtotal(cart));
const qty = $derived(count(cart));

function pick(p: CatalogProduct): void {
  ontouch();
  if (hasOptions(p, catalog) || p.variants.length > 1) {
    choosing = p;
    return;
  }
  const v = p.variants[0];
  if (v)
    oncart(
      add(cart, {
        product_id: p.id,
        variant_id: v.id,
        name: p.name,
        variant_name: v.name,
        unit_price: v.price,
      }),
    );
}

function chosen(
  productId: string,
  variantId: string,
  selection: Record<string, string[]>,
): "added" | "invalid" {
  const p = catalog.products.find((x) => x.id === productId);
  const v = p?.variants.find((x) => x.id === variantId);
  if (!p || !v) return "invalid";
  const mods = toLineModifiers(productGroups(p, catalog), selection);
  if (!mods) return "invalid";
  oncart(
    add(cart, {
      product_id: p.id,
      variant_id: v.id,
      name: p.name,
      variant_name: v.name,
      unit_price: v.price,
      modifier_ids: mods.map((x) => x.modifier_id),
      modifiers_total: mods.reduce((s, x) => s + x.price_delta, 0),
      modifier_names: mods.map((x) => x.name),
    }),
  );
  choosing = null;
  return "added";
}
</script>

<div
  class="mx-auto flex h-dvh max-w-[900px] flex-col bg-background text-foreground"
  data-testid="kiosk"
  data-phase={phase}
  role="presentation"
  onpointerdown={ontouch}
>
  {#if phase === "welcome"}
    <button type="button" class="grid flex-1 place-content-center gap-4 text-center" onclick={onstart} data-testid="kiosk-start">
      <span class="text-[48px] font-semibold">{m.welcome}</span>
      <span class="text-[21px] text-foreground-2">{m.welcomeHint}</span>
      <span class="mx-auto mt-4 inline-grid h-[72px] min-w-[280px] place-content-center rounded-lg bg-brand px-8 text-[21px] font-semibold text-brand-foreground">{m.start}</span>
    </button>
  {:else if phase === "waiting"}
    <div class="grid flex-1 place-content-center gap-4 text-center" role="status" data-testid="kiosk-waiting">
      <h1 class="text-[40px] font-semibold">{online ? m.waiting : m.waitingOffline}</h1>
      <p class="mx-auto max-w-[520px] text-[21px] text-foreground-2">{online ? m.waitingHint : m.waitingOfflineHint}</p>
      {#if slow}<p class="mx-auto max-w-[520px] text-[21px] font-medium">{m.waitingSlow}</p>{/if}
    </div>
  {:else if phase === "done"}
    <div class="grid flex-1 place-content-center gap-4 text-center" data-testid="kiosk-done">
      <h1 class="text-[44px] font-semibold">{m.done}</h1>
      <p class="text-[21px] text-foreground-2">{m.doneNumber}</p>
      <p class="num text-[72px] leading-none font-semibold" data-testid="kiosk-number">{label}</p>
      <p class="mx-auto max-w-[520px] text-[21px]">{m.doneHint}</p>
      <Button class="mx-auto mt-4 h-[72px] min-w-[280px] text-[21px]" onclick={onagain}>{m.doneAgain}</Button>
    </div>
  {:else}
    <header class="flex items-center justify-between border-b border-border px-6 py-4">
      <h1 class="text-[24px] font-semibold">{m.title}</h1>
    </header>
    {#if !online}
      <p class="bg-warning-soft px-6 py-2 text-[17px] text-warning-text" role="status">{m.offlineNote}</p>
    {/if}
    {#if notice}
      <p class="bg-destructive-soft px-6 py-3 text-[19px] text-destructive-text" role="alert" data-testid="kiosk-notice">{notice}</p>
    {:else if !canSend}
      <p class="bg-warning-soft px-6 py-3 text-[19px] text-warning-text" role="status" data-testid="kiosk-module-off">{m.moduleOff}</p>
    {/if}
    <div class="grid min-h-0 flex-1 grid-cols-[168px_1fr]">
      <nav class="flex flex-col gap-1 overflow-y-auto border-e border-border p-2" aria-label={m.title}>
        <Button variant={categoryId === null ? "default" : "ghost"} class="h-[56px] justify-start text-[17px]" onclick={() => (categoryId = null)}>{m.all}</Button>
        {#each catalog.categories as c (c.id)}
          <Button variant={categoryId === c.id ? "default" : "ghost"} class="h-[56px] justify-start text-[17px]" onclick={() => (categoryId = c.id)}>{c.name}</Button>
        {/each}
      </nav>
      <section class="min-h-0 overflow-y-auto p-4" aria-label={m.title}>
        {#if catalog.products.length === 0}
          <p class="p-6 text-center text-[19px] text-foreground-2" role="status">{m.noMenu}</p>
        {:else}
          <ul class="grid grid-cols-3 gap-3">
            {#each products as p (p.id)}
              {@const price = startingPrice(p)}
              <li>
                <button type="button" class="flex h-full min-h-[120px] w-full flex-col justify-between rounded-lg border border-border bg-background p-3 text-start" onclick={() => pick(p)} data-testid="kiosk-product">
                  <span class="text-[19px] font-medium">{p.name}</span>
                  <span class="num text-[17px] text-foreground-2">{price.from ? "mulai " : ""}{formatIDR(price.price)}</span>
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </section>
    </div>
    <footer class="grid gap-3 border-t border-border bg-surface-sunken p-4" data-testid="kiosk-cart">
      <div class="flex items-baseline justify-between">
        <h2 class="text-[21px] font-semibold">{m.cart}</h2>
        <span class="text-[17px] text-foreground-2">{fill(m.items, { count: qty })}</span>
      </div>
      {#if cart.lines.length === 0}
        <p class="text-[19px] text-foreground-2">{m.empty}</p>
      {:else}
        <ul class="grid max-h-[220px] gap-2 overflow-y-auto">
          {#each cart.lines as l (l.key)}
            <li class="flex items-center justify-between gap-3 text-[19px]">
              <span class="min-w-0 truncate">{l.name}{l.variant_name ? ` · ${l.variant_name}` : ""}{l.modifier_names.length > 0 ? ` (${l.modifier_names.join(", ")})` : ""}</span>
              <span class="flex shrink-0 items-center gap-2">
                <Button variant="outline" class="size-[52px] text-[22px]" aria-label={m.less} onclick={() => oncart(change(cart, l.key, -1))}>-</Button>
                <span class="num w-8 text-center font-semibold">{l.qty}</span>
                <Button variant="outline" class="size-[52px] text-[22px]" aria-label={m.more} onclick={() => oncart(change(cart, l.key, 1))}>+</Button>
                <Button variant="ghost" class="h-[52px] text-[17px]" onclick={() => oncart(remove(cart, l.key))}>{m.remove}</Button>
              </span>
            </li>
          {/each}
        </ul>
        <div class="flex items-baseline justify-between text-[21px]">
          <span>{m.subtotal}</span>
          <span class="num font-semibold" data-testid="kiosk-subtotal">{formatIDR(total)}</span>
        </div>
        <p class="text-[15px] text-foreground-2">{m.taxNote}</p>
      {/if}
      <div class="flex gap-3">
        <Button variant="outline" class="h-[64px] flex-1 text-[19px]" disabled={cart.lines.length === 0 || sending} onclick={() => oncart({ lines: [] })}>{m.clear}</Button>
        <Button class="h-[64px] flex-[2] text-[21px]" disabled={cart.lines.length === 0 || sending || !canSend} onclick={onsend} data-testid="kiosk-send">{sending ? m.sending : m.send}</Button>
      </div>
    </footer>
  {/if}
  <button type="button" class="absolute end-2 bottom-2 h-[44px] min-w-[44px] rounded px-2 text-[13px] text-foreground-2 opacity-40" onclick={onstaff} data-testid="kiosk-staff">{m.staff}</button>
</div>

<OptionsDialog product={choosing} {catalog} onadd={chosen} onclose={() => (choosing = null)} />
