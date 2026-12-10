<script lang="ts">
// Pemetaan listing: each listing of the shop, the catalog product it is linked to (or the equal-SKU suggestion), and
// the last sync status. Also "Tarik daftar produk", "Petakan otomatis", a hand-typed listing and the simulator.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { businessStore } from "../shell/instance.js";
import { dateTimeIn } from "../time.js";
import Panel from "../ui/panel.svelte";
import Select from "../ui/select.svelte";
import {
  type Listing,
  type MarketplaceApi,
  marketplaceProblemText,
  type Push,
  type Shop,
  type VariantRef,
} from "./api.js";
import { listingStatus, suggestionCount } from "./pure.js";

let {
  api,
  shop,
  onproblem,
  onchanged,
}: {
  api: MarketplaceApi;
  shop: Shop;
  onproblem: (p: unknown) => void;
  onchanged: () => void | Promise<void>;
} = $props();
const m = messages.marketplace.listings;
const sim = messages.marketplace.simulator;

let items = $state<Listing[]>([]);
let loading = $state(true);
let error = $state<string | null>(null);
let notice = $state<string | null>(null);
let busy = $state(false);

let picking = $state<string | null>(null);
let search = $state("");
let found = $state<VariantRef[]>([]);
let historyOf = $state<string | null>(null);
let history = $state<Push[]>([]);

let adding = $state(false);
let aRef = $state("");
let aTitle = $state("");
let aSku = $state("");

let simListing = $state("");
let simQty = $state("1");
let simPrice = $state("10000");

const suggestions = $derived(suggestionCount(items));
const zone = $derived(businessStore.timezone);

onMount(() => void load());

async function load(): Promise<void> {
  loading = true;
  const r = await api.listings(shop.id);
  loading = false;
  if (!r.ok) return onproblem(r.problem);
  items = r.data.listings;
  if (simListing === "" && items.length > 0) simListing = items[0].id;
}

async function run<T>(
  fn: () => Promise<{ ok: true; data: T } | { ok: false; problem: unknown }>,
  done?: (d: T) => string,
): Promise<void> {
  if (busy) return;
  busy = true;
  error = notice = null;
  const r = await fn();
  busy = false;
  if (!r.ok) {
    error = marketplaceProblemText(r.problem as Parameters<typeof marketplaceProblemText>[0]);
    return;
  }
  if (done) notice = done(r.data);
  await Promise.all([load(), onchanged()]);
}

const doImport = () =>
  run(
    () => api.importListings(shop.id),
    (d) => fill(m.imported, { added: d.added, mapped: d.mapped }),
  );
const doAutoMap = () =>
  run(
    () => api.autoMap(shop.id),
    (d) => (d.mapped === 0 ? m.noneMapped : fill(m.autoMapped, { count: d.mapped })),
  );
const mapTo = (l: Listing, variant: string | null) =>
  run(() => api.map(l.id, variant)).then(() => (picking = null));
const syncNow = (l: Listing) => run(() => api.pushNow(l.id));
const toggle = (l: Listing) => run(() => api.setSync(l.id, !l.sync_enabled));

async function searchVariants(): Promise<void> {
  const r = await api.variants(search);
  if (r.ok) found = r.data.variants;
}

function startPick(id: string): void {
  picking = picking === id ? null : id;
  search = "";
  if (picking) void searchVariants();
}

async function showHistory(l: Listing): Promise<void> {
  if (historyOf === l.id) {
    historyOf = null;
    return;
  }
  const r = await api.pushes(l.id);
  if (!r.ok) {
    error = marketplaceProblemText(r.problem);
    return;
  }
  history = r.data.pushes;
  historyOf = l.id;
}

async function addListing(): Promise<void> {
  if (aRef.trim() === "" || aTitle.trim() === "") {
    error = m.add;
    return;
  }
  await run(() =>
    api.addListing(shop.id, {
      id: uuidv7(),
      listing_ref: aRef.trim(),
      title: aTitle.trim(),
      ...(aSku.trim() ? { sku: aSku.trim() } : {}),
    }),
  );
  if (!error) {
    adding = false;
    aRef = aTitle = aSku = "";
  }
}

async function simulate(): Promise<void> {
  const l = items.find((x) => x.id === simListing);
  const qty = Number(simQty);
  const price = Number(simPrice.replace(/[Rp\s.]/g, ""));
  if (!l || !Number.isInteger(qty) || qty < 1 || !Number.isInteger(price) || price < 0) {
    error = sim.needListing;
    return;
  }
  await run(
    () =>
      api.simulate({
        shop_id: shop.id,
        lines: [
          {
            listing_ref: l.listing_ref,
            ...(l.sku ? { sku: l.sku } : {}),
            name: l.title,
            qty,
            unit_price: price,
          },
        ],
      }),
    () => sim.sent,
  );
}

function statusText(l: Listing): string {
  const s = listingStatus(l);
  const base = m.status[s.key];
  return s.key === "ok" && l.last_qty !== null ? fill(base, { qty: l.last_qty }) : base.replace(" {qty}", "");
}
const tone = (l: Listing) => listingStatus(l).tone;
</script>

<Panel title={m.title} description={m.lead} testid="marketplace-listings">
  {#snippet action()}
    <div class="flex flex-wrap gap-2">
      <Button size="sm" variant="outline" disabled={busy} onclick={doImport} data-testid="marketplace-import">{m.import}</Button>
      <Button size="sm" variant={suggestions > 0 ? "default" : "outline"} disabled={busy} onclick={doAutoMap} data-testid="marketplace-automap">{m.autoMap}{suggestions > 0 ? ` (${suggestions})` : ""}</Button>
      <Button size="sm" variant="outline" onclick={() => (adding = !adding)} data-testid="marketplace-add-listing">{m.add}</Button>
    </div>
  {/snippet}
  {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}
  {#if notice}<p class="text-[13px] text-muted-foreground" role="status" data-testid="marketplace-notice">{notice}</p>{/if}

  {#if adding}
    <form class="grid gap-3 sm:grid-cols-4 sm:items-end" onsubmit={(e) => { e.preventDefault(); void addListing(); }} novalidate>
      <Field label={m.addRef} maxlength={100} bind:value={aRef} data-testid="marketplace-add-ref" />
      <Field label={m.addTitle} maxlength={200} bind:value={aTitle} data-testid="marketplace-add-title" />
      <Field label={m.addSku} maxlength={100} bind:value={aSku} />
      <Button type="submit" disabled={busy}>{m.add}</Button>
    </form>
  {/if}

  {#if !loading && items.length === 0}
    <p class="rounded-lg border border-dashed border-border px-4 py-6 text-center text-foreground-2" data-testid="marketplace-listings-empty">{m.empty}. {m.emptyLead}</p>
  {:else}
    <div class="overflow-x-auto rounded-lg border border-border">
      <table class="w-full text-[14px]" data-testid="marketplace-listings-table">
        <thead class="text-[12px] text-foreground-2">
          <tr><th class="px-3 py-2 text-start">{m.cols.listing}</th><th class="px-3 py-2 text-start">{m.cols.product}</th><th class="px-3 py-2 text-start">{m.cols.sync}</th></tr>
        </thead>
        <tbody>
          {#each items as l (l.id)}
            <tr class="border-t border-border-2 align-top" data-testid="marketplace-listing">
              <td class="px-3 py-2">
                <p class="font-medium">{l.title}</p>
                <p class="num text-[12px] text-muted-foreground">{l.listing_ref}{l.sku ? ` · ${l.sku}` : ""}</p>
              </td>
              <td class="px-3 py-2">
                {#if l.variant}
                  <p>{l.variant.product_name}{l.variant.variant_name ? ` - ${l.variant.variant_name}` : ""}</p>
                  <p class="num text-[12px] text-muted-foreground">{l.variant.sku}</p>
                  {#if !l.variant.track_stock}<p class="text-[12px] text-muted-foreground">{m.untrackedHint}</p>{/if}
                  <Button size="sm" variant="ghost" onclick={() => mapTo(l, null)}>{m.unmap}</Button>
                {:else}
                  <p class="text-muted-foreground">{m.notMapped}</p>
                  {#if l.suggestion}
                    <p class="text-[12px]" data-testid="marketplace-suggestion">{fill(m.suggest, { product: `${l.suggestion.product_name}${l.suggestion.variant_name ? ` - ${l.suggestion.variant_name}` : ""}` })}</p>
                    <Button size="sm" onclick={() => mapTo(l, l.suggestion?.id ?? null)}>{m.useSuggestion}</Button>
                  {/if}
                  <Button size="sm" variant="outline" onclick={() => startPick(l.id)}>{m.choose}</Button>
                {/if}
                {#if picking === l.id}
                  <div class="mt-2 grid gap-2">
                    <Input placeholder={m.search} bind:value={search} oninput={() => void searchVariants()} />
                    <ul class="max-h-48 overflow-auto rounded-md border border-border">
                      {#each found as v (v.id)}
                        <li><button type="button" class="w-full px-2 py-1.5 text-start text-[13px] hover:bg-secondary" onclick={() => mapTo(l, v.id)}>{v.product_name}{v.variant_name ? ` - ${v.variant_name}` : ""} <span class="num text-muted-foreground">{v.sku}</span></button></li>
                      {/each}
                    </ul>
                  </div>
                {/if}
              </td>
              <td class="px-3 py-2">
                <Badge variant={tone(l) === "fail" ? "destructive" : tone(l) === "ok" ? "secondary" : "outline"} data-testid="marketplace-status">{statusText(l)}</Badge>
                {#if l.last_push_at}<p class="text-[12px] text-muted-foreground">{fill(m.lastAt, { at: dateTimeIn(l.last_push_at, zone) })}</p>{/if}
                {#if l.last_error}<p class="text-[12px] text-destructive-text">{l.last_error}</p>{/if}
                <div class="flex flex-wrap gap-1">
                  {#if l.variant}
                    <Button size="sm" variant="ghost" disabled={busy} onclick={() => syncNow(l)}>{m.syncNow}</Button>
                    <Button size="sm" variant="ghost" onclick={() => toggle(l)}>{l.sync_enabled ? m.pause : m.resume}</Button>
                  {/if}
                  <Button size="sm" variant="ghost" onclick={() => showHistory(l)}>{m.history}</Button>
                </div>
                {#if historyOf === l.id}
                  <ul class="mt-1 grid gap-0.5 text-[12px]">
                    {#each history as h (h.id)}
                      <li class="num">{dateTimeIn(h.at, zone)} · {h.qty} · {m.pushStatus[h.status]}{h.error ? ` · ${h.error}` : ""}</li>
                    {/each}
                  </ul>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}

  {#if items.length > 0}
    <div class="grid gap-2 border-t border-border-2 pt-3" data-testid="marketplace-simulator">
      <h3 class="text-[14px] font-semibold">{sim.title}</h3>
      <p class="text-[13px] text-muted-foreground">{sim.lead}</p>
      <form class="grid gap-3 sm:grid-cols-4 sm:items-end" onsubmit={(e) => { e.preventDefault(); void simulate(); }} novalidate>
        <Select label={sim.listing} bind:value={simListing}>
          {#each items as l (l.id)}<option value={l.id}>{l.title}</option>{/each}
        </Select>
        <Field label={sim.qty} inputmode="numeric" bind:value={simQty} />
        <Field label={sim.price} inputmode="numeric" bind:value={simPrice} />
        <Button type="submit" disabled={busy} data-testid="marketplace-simulate">{sim.send}</Button>
      </form>
    </div>
  {/if}
</Panel>
