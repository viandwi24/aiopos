<script lang="ts">
// Pesanan online (MOD-06): the owner's channels (GoFood, GrabFood, ...), each with its commission estimate and its own
// payment method, then the price list per channel and the sales report per channel. Nothing is required: "Pakai
// kanal bawaan" makes four editable channels in one tap. The provider connection is a mock for trying the flow.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Input } from "@pos/ui/ui/input";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import MotorcycleIcon from "phosphor-svelte/lib/Motorcycle";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { uuidv7 } from "#lib/ids.js";
import { type Channel, OnlineApi, onlineProblemText } from "#lib/online/api.js";
import PricesPanel from "#lib/online/prices-panel.svelte";
import ReportPanel from "#lib/online/report-panel.svelte";
import { nameTaken, parsePercent, percentText, validName } from "#lib/online/rules.js";
import { businessStore } from "#lib/shell/instance.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.online;
const c = m.channels;
const p = m.provider;
const client = makeApiClient();
const api = new OnlineApi(client, () => session.businessId);

type Method = { code: string; name: string };

let channels = $state<Channel[]>([]);
let methods = $state<Method[]>([]);
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let busy = $state(false);
let formError = $state<string | null>(null);

let newName = $state("");
// The edit boxes per channel: name and commission as typed, method and provider fields.
let edits = $state<
  Record<string, { name: string; commission: string; method: string; storeRef: string; outlet: string }>
>({});
let simSku = $state("");
let simQty = $state("1");
let simPrice = $state("");

const outlets = $derived(businessStore.outlets);
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403 && !notActive);
const active = $derived(channels.filter((x) => !x.archived));
const archived = $derived(channels.filter((x) => x.archived));

onMount(() => void load());

// Opened directly (refresh), the outlets can arrive after the channels: fill the empty choices then.
$effect(() => {
  const first = outlets[0]?.id;
  if (!first) return;
  for (const e of Object.values(edits)) if (e.outlet === "") e.outlet = first;
});

function sync(list: Channel[]): void {
  channels = list;
  edits = Object.fromEntries(
    list.map((x) => [
      x.id,
      {
        name: x.name,
        commission: percentText(x.commission_bp),
        method: x.payment_method_code ?? "",
        storeRef: x.provider_store_ref ?? "",
        outlet: x.inbound_outlet_id ?? outlets[0]?.id ?? "",
      },
    ]),
  );
}

async function load(): Promise<void> {
  loading = true;
  const r = await api.channels();
  if (!r.ok) {
    loading = false;
    problem = r.problem;
    return;
  }
  problem = null;
  sync(r.data.channels);
  const names = await guardNames();
  methods = names;
  loading = false;
}

async function guardNames(): Promise<Method[]> {
  try {
    const r = await client.GET("/payment-methods/names", {
      params: { header: { "X-Business-Id": session.businessId ?? "" } },
    });
    const items = r.data?.items ?? [];
    return items.filter((x) => x.kind === "manual" && x.enabled).map((x) => ({ code: x.code, name: x.name }));
  } catch {
    return [];
  }
}

function fail(pr: ApiProblem): void {
  formError = onlineProblemText(pr);
}

async function useDefaults(): Promise<void> {
  if (busy) return;
  busy = true;
  formError = null;
  const r = await api.createDefaults();
  busy = false;
  if (!r.ok) return fail(r.problem);
  toast.success(fill(c.defaultsAdded, { count: String(r.data.channels.length) }));
  await load();
}

async function add(event: SubmitEvent): Promise<void> {
  event.preventDefault();
  if (busy) return;
  formError = null;
  if (!validName(newName)) {
    formError = c.invalidName;
    return;
  }
  if (nameTaken(newName, channels)) {
    formError = c.taken;
    return;
  }
  busy = true;
  const r = await api.createChannel({ id: uuidv7(), name: newName.trim() });
  busy = false;
  if (!r.ok) return fail(r.problem);
  newName = "";
  toast.success(c.saved);
  await load();
}

async function save(x: Channel): Promise<void> {
  const e = edits[x.id];
  if (!e || busy) return;
  formError = null;
  const bp = parsePercent(e.commission);
  if (!validName(e.name)) {
    formError = c.invalidName;
    return;
  }
  if (nameTaken(e.name, channels, x.id)) {
    formError = c.taken;
    return;
  }
  if (bp === null) {
    formError = c.invalidCommission;
    return;
  }
  busy = true;
  const r = await api.updateChannel(x.id, {
    name: e.name.trim(),
    commission_bp: bp,
    payment_method_code: e.method === "" ? null : e.method,
  });
  busy = false;
  if (!r.ok) return fail(r.problem);
  toast.success(c.saved);
  await load();
}

async function setArchived(x: Channel, value: boolean): Promise<void> {
  const r = await api.updateChannel(x.id, { archived: value });
  if (!r.ok) return void toast.error(onlineProblemText(r.problem));
  await load();
}

async function connect(x: Channel, on: boolean): Promise<void> {
  const e = edits[x.id];
  if (!e) return;
  formError = null;
  const r = await api.updateChannel(
    x.id,
    on
      ? { provider_code: "mock", provider_store_ref: e.storeRef.trim(), inbound_outlet_id: e.outlet || null }
      : { provider_code: null, provider_store_ref: null, inbound_outlet_id: null },
  );
  if (!r.ok) return fail(r.problem);
  toast.success(c.saved);
  await load();
}

async function simulate(x: Channel): Promise<void> {
  const price = Number(simPrice.replace(/\D/g, ""));
  const qty = Number(simQty);
  if (simSku.trim() === "" || !Number.isInteger(qty) || qty < 1 || !Number.isSafeInteger(price)) {
    formError = p.needSku;
    return;
  }
  formError = null;
  const r = await api.simulate({
    channel_id: x.id,
    external_ref: `SIM-${Date.now().toString(36).toUpperCase()}`,
    lines: [{ sku: simSku.trim(), name: simSku.trim(), qty_milli: qty * 1000, unit_price: price }],
  });
  if (!r.ok) return fail(r.problem);
  toast.success(p.simulated);
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead} />

  {#if notActive}
    <Alert data-testid="online-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{onlineProblemText(problem)}</AlertDescription></Alert>
  {:else if loading}
    <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-16" /></div>
  {:else}
    {#if formError}
      <Alert variant="destructive" role="alert" data-testid="online-error"><AlertDescription>{formError}</AlertDescription></Alert>
    {/if}

    <Panel title={c.title}>
      {#if channels.length === 0}
        <EmptyState icon={MotorcycleIcon} title={c.empty} description={c.emptyLead} testid="online-empty">
          {#snippet action()}<Button disabled={busy} onclick={useDefaults} data-testid="online-defaults">{c.useDefaults}</Button>{/snippet}
        </EmptyState>
      {/if}
      <ul class="grid gap-3">
        {#each active as x (x.id)}
          {@const e = edits[x.id]}
          {#if e}
            <li class="grid gap-3 rounded-lg border border-border p-3 sm:grid-cols-[1fr_140px_1fr_auto]" data-testid="online-channel">
              <label class="grid gap-1 text-[13px] font-medium">{c.name}<Input bind:value={e.name} maxlength={40} autocomplete="off" data-testid="online-name" /></label>
              <label class="grid gap-1 text-[13px] font-medium">{c.commission}<Input bind:value={e.commission} inputmode="decimal" autocomplete="off" class="num" data-testid="online-commission" /></label>
              <label class="grid gap-1 text-[13px] font-medium">{c.method}
                <select class="h-9 rounded-md border border-border bg-background px-2" bind:value={e.method} data-testid="online-method">
                  <option value="">{c.noMethod}</option>
                  {#each methods as mm (mm.code)}<option value={mm.code}>{mm.name}</option>{/each}
                </select>
              </label>
              <div class="flex items-end gap-2">
                <Button disabled={busy} onclick={() => save(x)} data-testid="online-save">{c.save}</Button>
                <Button variant="ghost" onclick={() => setArchived(x, true)}>{c.archive}</Button>
              </div>
              <p class="text-[12px] text-foreground-2 sm:col-span-4">{x.price_count > 0 ? fill(c.prices, { count: String(x.price_count) }) : c.noPrices} · {c.commissionHint}</p>
            </li>
          {/if}
        {/each}
      </ul>
      {#if archived.length > 0}
        <ul class="grid gap-2">
          {#each archived as x (x.id)}
            <li class="flex items-center justify-between rounded-lg border border-dashed border-border px-3 py-2">
              <span class="flex items-center gap-2">{x.name} <Badge variant="secondary">{c.archived}</Badge></span>
              <Button variant="ghost" onclick={() => setArchived(x, false)}>{c.restore}</Button>
            </li>
          {/each}
        </ul>
      {/if}
      <form class="flex flex-wrap items-end gap-3" onsubmit={add} novalidate data-testid="online-add">
        <label class="grid gap-1 text-[13px] font-medium">{c.add}<Input bind:value={newName} maxlength={40} placeholder={c.namePlaceholder} autocomplete="off" data-testid="online-new-name" /></label>
        <Button type="submit" variant="outline" disabled={busy}>{c.add}</Button>
        {#if channels.length > 0}<Button type="button" variant="ghost" disabled={busy} onclick={useDefaults}>{c.useDefaults}</Button>{/if}
      </form>
    </Panel>

    {#if active.length > 0}
      <PricesPanel channels={channels} />
    {/if}
    <ReportPanel />

    {#if active.length > 0}
      <Panel title={p.title}>
        <p class="text-[13px] text-foreground-2">{p.lead}</p>
        <ul class="grid gap-3">
          {#each active as x (x.id)}
            {@const e = edits[x.id]}
            {#if e}
              <li class="grid gap-2 rounded-lg border border-border p-3" data-testid="online-provider">
                <span class="text-[14px] font-semibold">{x.name}</span>
                {#if x.provider_code}
                  <p class="text-[13px] text-foreground-2">{p.connected}: {x.provider_store_ref}</p>
                  {#if x.provider_connect_code}<p class="text-[12px] text-foreground-2">{p.connectCode}: <code class="font-mono" data-testid="online-connect-code">{x.provider_connect_code}</code></p>{/if}
                  <div class="flex flex-wrap items-end gap-2">
                    <label class="grid gap-1 text-[12px]">{p.sku}<Input bind:value={simSku} class="w-[160px]" autocomplete="off" /></label>
                    <label class="grid gap-1 text-[12px]">{p.qty}<Input bind:value={simQty} inputmode="numeric" class="num w-[70px]" /></label>
                    <label class="grid gap-1 text-[12px]">{p.price}<Input bind:value={simPrice} inputmode="numeric" class="num w-[110px]" /></label>
                    <Button variant="outline" onclick={() => simulate(x)} data-testid="online-simulate">{p.simulate}</Button>
                    <Button variant="ghost" onclick={() => connect(x, false)}>{p.disconnect}</Button>
                  </div>
                {:else}
                  <div class="flex flex-wrap items-end gap-2">
                    <label class="grid gap-1 text-[12px]">{p.storeRef}<Input bind:value={e.storeRef} maxlength={100} class="w-[200px]" autocomplete="off" data-testid="online-store-ref" /></label>
                    <label class="grid gap-1 text-[12px]">{p.outlet}
                      <select class="h-9 rounded-md border border-border bg-background px-2" bind:value={e.outlet}>
                        <option value="">{p.noOutlet}</option>
                        {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
                      </select>
                    </label>
                    <Button variant="outline" disabled={e.storeRef.trim() === "" || e.outlet === ""} onclick={() => connect(x, true)} data-testid="online-connect">{p.connect}</Button>
                  </div>
                {/if}
              </li>
            {/if}
          {/each}
        </ul>
      </Panel>
    {/if}
  {/if}
</main>
