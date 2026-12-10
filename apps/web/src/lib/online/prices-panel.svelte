<script lang="ts">
// Harga per kanal: the owner picks a channel and types a price next to each product variant; empty means the catalog
// price. Only the changed prices are sent (rules.ts). Rupiah are whole numbers.
import { formatIDR } from "@pos/ui";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { CatalogApi } from "#lib/catalog/api.js";
import type { Product } from "#lib/catalog/summary.js";
import { fill } from "#lib/catalog/text.js";
import Panel from "#lib/ui/panel.svelte";
import { type Channel, OnlineApi, onlineProblemText } from "./api.js";
import { priceChanges } from "./rules.js";

let { channels }: { channels: Channel[] } = $props();

const m = messages.online.prices;
const client = makeApiClient();
const api = new OnlineApi(client, () => session.businessId);
const catalog = new CatalogApi(client, () => session.businessId);

let channelId = $state("");
let products = $state<Product[]>([]);
let saved = $state<Record<string, number>>({});
let typed = $state<Record<string, string>>({});
let query = $state("");
let busy = $state(false);
let error = $state<string | null>(null);
let run = 0;

const active = $derived(channels.filter((c) => !c.archived));
const rows = $derived(
  products
    .filter((p) => query.trim() === "" || p.name.toLowerCase().includes(query.trim().toLowerCase()))
    .flatMap((p) => p.variants.filter((v) => !v.archived).map((v) => ({ product: p, variant: v }))),
);

async function loadProducts(): Promise<void> {
  const all: Product[] = [];
  let cursor: string | null = null;
  for (let page = 0; page < 20; page++) {
    const r = await catalog.listProducts({ cursor });
    if (!r.ok) {
      error = m.loadFailed;
      return;
    }
    all.push(...(r.data.items ?? []));
    cursor = r.data.next_cursor ?? null;
    if (!cursor) break;
  }
  products = all;
}

async function pick(id: string): Promise<void> {
  channelId = id;
  typed = {};
  saved = {};
  error = null;
  if (!id) return;
  const mine = ++run;
  if (products.length === 0) await loadProducts();
  const r = await api.prices(id);
  if (mine !== run) return;
  if (!r.ok) {
    error = onlineProblemText(r.problem);
    return;
  }
  saved = Object.fromEntries(r.data.prices.map((p) => [p.variant_id, p.price]));
  typed = Object.fromEntries(r.data.prices.map((p) => [p.variant_id, String(p.price)]));
}

async function save(): Promise<void> {
  if (busy || !channelId) return;
  error = null;
  const changes = priceChanges(typed, saved);
  if (changes === null) {
    error = m.invalid;
    return;
  }
  if (changes.length === 0) {
    toast.message(m.nothing);
    return;
  }
  busy = true;
  const r = await api.setPrices(channelId, changes);
  busy = false;
  if (!r.ok) {
    error = onlineProblemText(r.problem);
    return;
  }
  toast.success(fill(m.saved, { count: String(changes.length) }));
  await pick(channelId);
}
</script>

<Panel title={m.title}>
  <p class="text-[13px] text-foreground-2">{m.lead}</p>
  <label class="grid gap-1 text-[13px] font-medium">
    {m.channel}
    <select class="h-9 rounded-md border border-border bg-background px-2" value={channelId} onchange={(e) => void pick(e.currentTarget.value)} data-testid="online-price-channel">
      <option value="">{m.pick}</option>
      {#each active as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
    </select>
  </label>
  {#if error}<p class="text-[13px] text-destructive" role="alert" data-testid="online-price-error">{error}</p>{/if}
  {#if channelId}
    <Input bind:value={query} placeholder={m.search} aria-label={m.search} autocomplete="off" />
    <div class="max-h-[420px] overflow-y-auto rounded-lg border border-border">
      <table class="w-full text-[14px]" data-testid="online-price-table">
        <thead class="sticky top-0 bg-card text-start text-[12px] text-foreground-2">
          <tr><th class="px-3 py-2 text-start">{m.product}</th><th class="px-3 py-2 text-end">{m.catalog}</th><th class="w-[160px] px-3 py-2 text-end">{m.price}</th></tr>
        </thead>
        <tbody>
          {#each rows as r (r.variant.id)}
            <tr class="border-t border-border-2">
              <td class="px-3 py-2">{r.product.name}{r.variant.name && r.product.variants.length > 1 ? ` · ${r.variant.name}` : ""}</td>
              <td class="num px-3 py-2 text-end text-foreground-2">{formatIDR(r.variant.price)}</td>
              <td class="px-3 py-1.5">
                <Input
                  class="num h-9 text-end"
                  inputmode="numeric"
                  autocomplete="off"
                  aria-label={`${m.price} ${r.product.name}`}
                  value={typed[r.variant.id] ?? ""}
                  oninput={(e) => (typed = { ...typed, [r.variant.id]: e.currentTarget.value })}
                />
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <div><Button disabled={busy} onclick={save} data-testid="online-price-save">{m.save}</Button></div>
  {/if}
</Panel>
