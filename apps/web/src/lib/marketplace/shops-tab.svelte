<script lang="ts">
// Toko dan stok: the connected shops (connect, buffer, estimated fee, connect code) and, for the chosen shop, the
// mapping table with its sync status and the dev simulator.
import { Field } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Button } from "@pos/ui/ui/button";
import HandbagIcon from "phosphor-svelte/lib/Handbag";
import { onMount } from "svelte";
import { messages } from "#lib";
import { fill } from "../catalog/text.js";
import { uuidv7 } from "../ids.js";
import { parsePercent, percentText } from "../online/rules.js";
import { businessStore } from "../shell/instance.js";
import EmptyState from "../ui/empty-state.svelte";
import Panel from "../ui/panel.svelte";
import Select from "../ui/select.svelte";
import { type MarketplaceApi, marketplaceProblemText, type Shop } from "./api.js";
import ListingsPanel from "./listings-panel.svelte";
import { parseBuffer } from "./pure.js";

let { api, onproblem }: { api: MarketplaceApi; onproblem: (p: unknown) => void } = $props();
const m = messages.marketplace;

let shops = $state<Shop[]>([]);
let loading = $state(true);
let current = $state("");
let adding = $state(false);
let error = $state<string | null>(null);
let saved = $state(false);
let busy = $state(false);

let name = $state("");
let outlet = $state("");
let buffer = $state("");
let fee = $state("");
// Edit fields of the chosen shop.
let eBuffer = $state("");
let eFee = $state("");

const shop = $derived(shops.find((s) => s.id === current) ?? null);

onMount(() => void load());

async function load(): Promise<void> {
  loading = true;
  const r = await api.shops();
  loading = false;
  if (!r.ok) return onproblem(r.problem);
  shops = r.data.shops;
  if (!shops.some((s) => s.id === current)) current = shops[0]?.id ?? "";
  adding = shops.length === 0 ? adding : adding;
}

$effect(() => {
  if (shop) {
    eBuffer = shop.buffer_qty === 0 ? "" : String(shop.buffer_qty);
    eFee = percentText(shop.fee_bp);
  }
});

$effect(() => {
  if (outlet === "" && businessStore.outlets.length > 0) outlet = businessStore.outlets[0].id;
});

async function connect(): Promise<void> {
  const b = parseBuffer(buffer);
  const f = parsePercent(fee);
  if (name.trim() === "") {
    error = m.shop.needName;
    return;
  }
  if (outlet === "") {
    error = m.shop.needOutlet;
    return;
  }
  if (b === null) {
    error = m.shop.badBuffer;
    return;
  }
  if (f === null) {
    error = m.shop.badFee;
    return;
  }
  busy = true;
  error = null;
  const r = await api.connect({
    id: uuidv7(),
    name: name.trim(),
    outlet_id: outlet,
    buffer_qty: b,
    fee_bp: f,
  });
  busy = false;
  if (!r.ok) {
    error = marketplaceProblemText(r.problem);
    return;
  }
  adding = false;
  name = buffer = fee = "";
  current = r.data.id;
  await load();
}

async function saveShop(): Promise<void> {
  if (!shop) return;
  const b = parseBuffer(eBuffer);
  const f = parsePercent(eFee);
  if (b === null) {
    error = m.shop.badBuffer;
    return;
  }
  if (f === null) {
    error = m.shop.badFee;
    return;
  }
  busy = true;
  error = null;
  saved = false;
  const r = await api.updateShop(shop.id, { buffer_qty: b, fee_bp: f });
  busy = false;
  if (!r.ok) {
    error = marketplaceProblemText(r.problem);
    return;
  }
  saved = true;
  await load();
}

async function archive(): Promise<void> {
  if (!shop) return;
  const r = await api.updateShop(shop.id, { archived: true });
  if (!r.ok) {
    error = marketplaceProblemText(r.problem);
    return;
  }
  await load();
}
</script>

<div class="grid gap-[14px]" data-testid="marketplace-shops">
  <p class="text-[13px] text-muted-foreground">{m.mockNote}</p>
  {#if error}<Alert variant="destructive" role="alert"><AlertDescription>{error}</AlertDescription></Alert>{/if}

  {#if !loading && shops.length === 0 && !adding}
    <EmptyState icon={HandbagIcon} title={m.shop.empty} description={m.shop.emptyLead} testid="marketplace-empty">
      {#snippet action()}<Button onclick={() => (adding = true)} data-testid="marketplace-connect">{m.shop.connect}</Button>{/snippet}
    </EmptyState>
  {/if}

  {#if adding}
    <Panel title={m.shop.connect}>
      <form class="grid gap-3 sm:grid-cols-2" onsubmit={(e) => { e.preventDefault(); void connect(); }} novalidate data-testid="marketplace-connect-form">
        <Field label={m.shop.name} placeholder={m.shop.namePlaceholder} maxlength={60} bind:value={name} data-testid="marketplace-name" />
        <Select label={m.shop.outlet} bind:value={outlet} data-testid="marketplace-outlet">
          {#each businessStore.outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
        </Select>
        <Field label={m.shop.buffer} hint={m.shop.bufferHint} inputmode="numeric" bind:value={buffer} data-testid="marketplace-buffer" />
        <Field label={m.shop.fee} hint={m.shop.feeHint} inputmode="decimal" bind:value={fee} data-testid="marketplace-fee" />
        <div class="flex gap-2 sm:col-span-2">
          <Button type="submit" disabled={busy} data-testid="marketplace-connect-save">{m.shop.connectBtn}</Button>
          <Button type="button" variant="outline" onclick={() => (adding = false)}>{m.shop.cancel}</Button>
        </div>
      </form>
    </Panel>
  {/if}

  {#if shop}
    <Panel title={m.shop.title}>
      {#snippet action()}
        <Button size="sm" variant="outline" onclick={() => (adding = true)} data-testid="marketplace-add-shop">{m.shop.connect}</Button>
      {/snippet}
      <div class="flex flex-wrap items-end gap-3">
        {#if shops.length > 1}
          <Select label={m.shop.title} bind:value={current} data-testid="marketplace-shop-select">
            {#each shops as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
          </Select>
        {:else}
          <p class="text-[15px] font-semibold" data-testid="marketplace-shop-name">{shop.name}</p>
        {/if}
        <p class="text-[13px] text-muted-foreground">
          {shop.outlet_name} · {fill(m.shop.listings, { mapped: shop.mapped_count, count: shop.listing_count })}
          {#if shop.failed_count > 0}· <span class="text-destructive-text">{fill(m.shop.failed, { count: shop.failed_count })}</span>{/if}
        </p>
      </div>
      <form class="grid items-end gap-3 sm:grid-cols-3" onsubmit={(e) => { e.preventDefault(); void saveShop(); }} novalidate>
        <Field label={m.shop.buffer} hint={m.shop.bufferHint} inputmode="numeric" bind:value={eBuffer} data-testid="marketplace-edit-buffer" />
        <Field label={m.shop.fee} hint={m.shop.feeHint} inputmode="decimal" bind:value={eFee} data-testid="marketplace-edit-fee" />
        <div class="flex items-center gap-2">
          <Button type="submit" disabled={busy} data-testid="marketplace-save">{m.shop.save}</Button>
          {#if saved}<span class="text-[13px] text-muted-foreground" role="status">{m.shop.saved}</span>{/if}
        </div>
      </form>
      {#if shop.connect_code}
        <div class="grid gap-1 text-[13px]">
          <span class="font-medium">{m.shop.connectCode}</span>
          <code class="num w-fit rounded-md bg-secondary px-2 py-1" data-testid="marketplace-connect-code">{shop.connect_code}</code>
          <span class="text-muted-foreground">{m.shop.connectCodeHint}</span>
        </div>
      {/if}
      <div><Button size="sm" variant="ghost" onclick={archive}>{m.shop.archive}</Button></div>
    </Panel>
    {#key shop.id}
      <ListingsPanel {api} {shop} {onproblem} onchanged={load} />
    {/key}
  {/if}
</div>
