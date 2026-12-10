<script lang="ts">
// Toko online (PAR-18): the owner's side of the shop. Tabs: summary, orders (with the order's next steps and the mock
// courier button), products on the shop, settings, own-courier city rates and the link page. Everything the mock providers
// do is labelled "Mode uji (tiruan)".
import { formatIDR } from "@pos/ui";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import {
  type AdminLink,
  type CatalogProduct,
  type OrderDetail,
  type OrderRow,
  type Overview,
  type Rate,
  type Settings,
  StorefrontApi,
  storeProblemText,
} from "#lib/storefront/api.js";
import { coordinateText, mapUrl, parseCoordinate } from "#lib/storefront/map.js";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";
import SwitchRow from "#lib/ui/switch-row.svelte";

const m = messages.storefront.admin;
const ms = messages.storefront.status;
const api = new StorefrontApi(makeApiClient(), () => session.businessId);

type Tab = "overview" | "orders" | "products" | "settings" | "rates" | "links";
const TABS: Tab[] = ["overview", "orders", "products", "settings", "rates", "links"];
let tab = $state<Tab>("overview");
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let overview = $state<Overview | null>(null);
let settings = $state<Settings | null>(null);
let orders = $state<OrderRow[]>([]);
let statusFilter = $state("");
let detail = $state<OrderDetail | null>(null);
let products = $state<CatalogProduct[]>([]);
let rates = $state<Rate[]>([]);
let links = $state<AdminLink[]>([]);
let busy = $state(false);
let trackingNo = $state("");
let actionNote = $state("");
let newRate = $state({ city: "", fee: 0, eta: "" });
let newLink = $state<{ kind: "store" | "social" | "custom"; label: string; url: string }>({
  kind: "social",
  label: "",
  url: "",
});

const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403 && !notActive);
const hhmm = (iso: string) =>
  new Date(iso).toLocaleString("id-ID", {
    day: "numeric",
    month: "short",
    hour: "2-digit",
    minute: "2-digit",
  });
const fail = (p: ApiProblem) => toast.error(storeProblemText(p));

async function loadOverview() {
  const r = await api.overview();
  loading = false;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  overview = r.data;
  settings = { ...r.data.settings };
}
async function loadOrders() {
  const r = await api.orders(statusFilter || undefined);
  if (r.ok) orders = r.data.items;
  else fail(r.problem);
}
async function loadProducts() {
  const r = await api.products();
  if (r.ok) products = r.data;
  else fail(r.problem);
}
async function loadRates() {
  const r = await api.rates();
  if (r.ok) rates = r.data;
  else fail(r.problem);
}
async function loadLinks() {
  const r = await api.links();
  if (r.ok) links = r.data;
  else fail(r.problem);
}

let started = false;
$effect(() => {
  if (started || !session.businessId) return;
  started = true;
  void loadOverview();
});

function open(next: Tab) {
  tab = next;
  detail = null;
  if (next === "orders") void loadOrders();
  if (next === "products") void loadProducts();
  if (next === "rates") void loadRates();
  if (next === "links") void loadLinks();
  if (next === "overview") void loadOverview();
}

let latText = $state("");
let lngText = $state("");
let locating = $state(false);
$effect(() => {
  // The inputs follow what the server holds whenever the settings are (re)loaded.
  latText = coordinateText(settings?.latitude);
  lngText = coordinateText(settings?.longitude);
});

function useMyLocation() {
  if (!navigator.geolocation) return toast.error(m.locationDenied);
  locating = true;
  navigator.geolocation.getCurrentPosition(
    (pos) => {
      locating = false;
      latText = coordinateText(pos.coords.latitude);
      lngText = coordinateText(pos.coords.longitude);
    },
    () => {
      locating = false;
      toast.error(m.locationDenied);
    },
    { timeout: 10000, maximumAge: 60000 },
  );
}

async function saveSettings() {
  if (!settings || busy) return;
  const lat = parseCoordinate(latText, 90);
  const lng = parseCoordinate(lngText, 180);
  if (lat === "invalid" || lng === "invalid" || (lat === null) !== (lng === null))
    return toast.error(m.mapInvalid);
  settings = { ...settings, latitude: lat, longitude: lng };
  busy = true;
  const r = await api.saveSettings(settings);
  busy = false;
  if (!r.ok) return fail(r.problem);
  settings = r.data;
  toast.success(m.saved);
  void loadOverview();
}

async function toggleProduct(p: CatalogProduct, listed: boolean) {
  const r = await api.setProduct(p.product_id, { listed, description: p.description, weight_g: p.weight_g });
  if (!r.ok) return fail(r.problem);
  products = products.map((x) => (x.product_id === p.product_id ? { ...x, listed } : x));
}

async function addRate() {
  if (busy || !newRate.city.trim()) return;
  busy = true;
  const eta = Number(newRate.eta);
  const r = await api.addRate({
    city: newRate.city.trim(),
    fee: Math.trunc(Number(newRate.fee) || 0),
    ...(eta > 0 ? { eta_days: Math.trunc(eta) } : {}),
  });
  busy = false;
  if (!r.ok) return fail(r.problem);
  newRate = { city: "", fee: 0, eta: "" };
  void loadRates();
}
async function removeRate(id: string) {
  const r = await api.removeRate(id);
  if (!r.ok) return fail(r.problem);
  void loadRates();
}

async function addLink() {
  if (busy || !newLink.label.trim() || !newLink.url.trim()) return;
  busy = true;
  const r = await api.addLink({
    ...newLink,
    label: newLink.label.trim(),
    url: newLink.url.trim(),
    enabled: true,
  });
  busy = false;
  if (!r.ok) return fail(r.problem);
  newLink = { kind: "social", label: "", url: "" };
  void loadLinks();
}
async function removeLink(id: string) {
  const r = await api.removeLink(id);
  if (!r.ok) return fail(r.problem);
  void loadLinks();
}

async function show(o: OrderRow) {
  const r = await api.order(o.id);
  if (!r.ok) return fail(r.problem);
  detail = r.data;
  trackingNo = r.data.shipment?.tracking_no ?? "";
  actionNote = "";
}
async function act(action: keyof typeof m.actions) {
  if (!detail || busy) return;
  busy = true;
  const r = await api.act(detail.id, {
    action,
    ...(actionNote.trim() ? { note: actionNote.trim() } : {}),
    ...(action === "set_tracking" && trackingNo.trim() ? { tracking_no: trackingNo.trim() } : {}),
  });
  busy = false;
  if (!r.ok) return fail(r.problem);
  detail = r.data;
  void loadOrders();
}
async function simulate(status: "picked_up" | "in_transit" | "delivered" | "failed") {
  if (!detail || busy) return;
  busy = true;
  const r = await api.simulateCourier(detail.id, status);
  busy = false;
  if (!r.ok) return fail(r.problem);
  detail = r.data;
  void loadOrders();
}
</script>

<div class="grid gap-6" data-testid="storefront-admin">
  <PageHeader title={m.title} lead={m.lead} />

  {#if loading}
    <Skeleton class="h-40 w-full" />
  {:else if notActive}
    <EmptyState title={m.notActive} />
  {:else if forbidden}
    <Alert><AlertDescription>{messages.storefront.errors.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert><AlertDescription>{storeProblemText(problem)}</AlertDescription></Alert>
  {:else if overview && settings}
    {#if overview.courier_mode === "mock"}
      <Alert data-testid="storefront-testmode"><AlertDescription><strong>{m.testMode}.</strong> {m.testModeHint}</AlertDescription></Alert>
    {/if}

    <nav class="flex flex-wrap gap-2" aria-label={m.title}>
      {#each TABS as t (t)}
        <Button variant={tab === t ? "default" : "outline"} class="h-10" data-testid={`storefront-tab-${t}`} onclick={() => open(t)}>{m.tabs[t]}</Button>
      {/each}
    </nav>

    {#if tab === "overview"}
      <Panel title={m.tabs.overview}>
        {#if overview.shop_url_path}
          <p class="text-[14px]"><span class="font-medium">{m.shopUrl}:</span> <a class="underline" href={overview.shop_url_path} target="_blank" rel="noopener" data-testid="storefront-url">{overview.shop_url_path}</a></p>
          <p class="text-[14px]"><span class="font-medium">{m.linkUrl}:</span> <a class="underline" href={overview.link_url_path} target="_blank" rel="noopener">{overview.link_url_path}</a></p>
        {:else}
          <p class="text-[14px] text-foreground-2">{m.notSetUp}</p>
        {/if}
        <p class="text-[14px]">{fill(m.listed, { count: overview.listed })}</p>
        <p class="text-[14px]">{fill(m.courierMode, { mode: overview.courier_mode })}</p>
        {#if !overview.qris_available}<p class="text-[13px] text-muted-foreground">{m.qrisOff}</p>{/if}
        <h3 class="mt-2 text-[13px] font-semibold text-foreground-2">{m.counts}</h3>
        <ul class="flex flex-wrap gap-2">
          {#each Object.entries(overview.counts) as [k, n] (k)}<li><Badge variant="secondary">{ms[k as keyof typeof ms] ?? k}: {n}</Badge></li>{/each}
        </ul>
      </Panel>
    {:else if tab === "orders"}
      {#if detail}
        <Panel title={`${m.detail} ${detail.code}`}>
          <div class="flex flex-wrap gap-2"><Badge>{ms[detail.status as keyof typeof ms] ?? detail.status}</Badge><Badge variant="secondary">{messages.storefront.payStatus[detail.payment_status as keyof typeof messages.storefront.payStatus] ?? detail.payment_status}</Badge></div>
          <h3 class="text-[13px] font-semibold text-foreground-2">{m.items}</h3>
          <ul class="text-[14px]">{#each detail.line_items as l (l.variant_id)}<li class="flex justify-between"><span>{l.qty} × {l.name}</span><span class="num">{formatIDR(l.amount)}</span></li>{/each}</ul>
          <p class="num text-[15px] font-semibold">{formatIDR(detail.total)}</p>
          <h3 class="text-[13px] font-semibold text-foreground-2">{m.buyer}</h3>
          {#if detail.buyer && !detail.buyer.anonymized}
            <p class="text-[14px]" data-testid="storefront-buyer">{detail.buyer.recipient} · {detail.buyer.phone}<br />{detail.buyer.address} {detail.buyer.city}</p>
          {:else}<p class="text-[13px] text-muted-foreground">{m.buyerGone}</p>{/if}
          {#if detail.note}<p class="text-[14px]"><span class="font-medium">{m.note}:</span> {detail.note}</p>{/if}
          {#if detail.bill_linked}<p class="text-[13px] text-muted-foreground">{m.linkedBill}</p>{/if}
          {#if detail.shipment}
            <p class="text-[14px]">{detail.shipment.courier_name}{detail.shipment.sample ? ` (${messages.storefront.shop.sample})` : ""} · {detail.shipment.status}{detail.shipment.tracking_no ? ` · ${detail.shipment.tracking_no}` : ""}</p>
          {/if}
          <div class="grid gap-2">
            <input class="h-11 rounded-md border border-border bg-background px-3" placeholder={m.proof} bind:value={actionNote} maxlength="200" />
            {#if detail.actions.includes("set_tracking") || detail.shipment?.kind === "own_courier"}
              <input class="h-11 rounded-md border border-border bg-background px-3" placeholder={m.trackingNo} bind:value={trackingNo} maxlength="60" />
            {/if}
            <div class="flex flex-wrap gap-2">
              {#each detail.actions as a (a)}
                <Button variant={a === "cancel" ? "outline" : "default"} class="h-11" disabled={busy} data-testid={`storefront-act-${a}`} onclick={() => act(a as keyof typeof m.actions)}>{m.actions[a as keyof typeof m.actions] ?? a}</Button>
              {/each}
            </div>
          </div>
          {#if detail.courier_simulator && detail.shipment?.kind === "provider"}
            <div class="grid gap-2 rounded-lg border border-dashed border-border p-3" data-testid="storefront-simulate">
              <p class="text-[13px] font-medium">{m.simulateCourier} · {m.testMode}</p>
              <div class="flex flex-wrap gap-2">
                {#each ["picked_up", "in_transit", "delivered", "failed"] as s (s)}
                  <Button variant="outline" class="h-10" disabled={busy} data-testid={`storefront-sim-${s}`} onclick={() => simulate(s as "picked_up")}>{m.simulate[s as keyof typeof m.simulate]}</Button>
                {/each}
              </div>
            </div>
          {/if}
          <h3 class="text-[13px] font-semibold text-foreground-2">{m.history}</h3>
          <ol class="text-[13px]">{#each detail.history as h, i (i)}<li>{hhmm(h.at)} · {h.kind}{h.to_status ? ` → ${ms[h.to_status as keyof typeof ms] ?? h.to_status}` : ""}{h.note ? ` · ${h.note}` : ""}</li>{/each}</ol>
          <Button variant="ghost" class="h-10" onclick={() => (detail = null)}>{messages.common.back ?? "Kembali"}</Button>
        </Panel>
      {:else}
        <div class="flex flex-wrap gap-2">
          <Button variant={statusFilter === "" ? "default" : "outline"} class="h-9" onclick={() => { statusFilter = ""; void loadOrders(); }}>{m.all}</Button>
          {#each Object.keys(ms) as s (s)}
            <Button variant={statusFilter === s ? "default" : "outline"} class="h-9" onclick={() => { statusFilter = s; void loadOrders(); }}>{ms[s as keyof typeof ms]}</Button>
          {/each}
        </div>
        {#if orders.length === 0}
          <EmptyState title={m.ordersEmpty} />
        {:else}
          <ul class="grid gap-2" data-testid="storefront-orders">
            {#each orders as o (o.id)}
              <li><button type="button" class="grid w-full gap-1 rounded-lg border border-border bg-card p-3 text-left" data-testid="storefront-order" onclick={() => show(o)}>
                <span class="flex justify-between gap-2"><span class="text-[15px] font-semibold">{o.code} · {o.recipient || "—"}</span><span class="num">{formatIDR(o.total)}</span></span>
                <span class="flex flex-wrap gap-2 text-[13px] text-foreground-2"><Badge>{ms[o.status as keyof typeof ms] ?? o.status}</Badge><span>{hhmm(o.created_at)}</span></span>
              </button></li>
            {/each}
          </ul>
        {/if}
      {/if}
    {:else if tab === "products"}
      <Panel title={m.tabs.products}>
        <ul class="grid gap-3">
          {#each products as p (p.product_id)}
            <li><label class="flex items-center justify-between gap-3 text-[14px]"><span>{p.name} · <span class="num">{formatIDR(p.price)}</span></span><span class="flex items-center gap-2">{m.list}<input type="checkbox" role="switch" checked={p.listed} data-testid="storefront-listed" onchange={(e) => toggleProduct(p, e.currentTarget.checked)} /></span></label></li>
          {/each}
        </ul>
      </Panel>
    {:else if tab === "settings"}
      <Panel title={m.tabs.settings}>
        <div class="grid gap-3">
          {#each [["slug", m.slug], ["store_name", m.storeName], ["tagline", m.tagline], ["description", m.description], ["opens_text", m.opensText], ["transfer_info", m.transferInfo], ["origin_city", m.originCity], ["link_title", m.linkTitle], ["link_bio", m.linkBio]] as [key, label] (key)}
            <label class="grid gap-1 text-[14px] font-medium">{label}
              <input class="h-11 rounded-md border border-border bg-background px-3 font-normal" data-testid={`storefront-${key}`} bind:value={settings[key as "slug"]} />
            </label>
          {/each}
          <fieldset class="grid gap-2 rounded-lg border border-border p-3" data-testid="storefront-map">
            <legend class="px-1 text-[14px] font-medium">{m.mapTitle}</legend>
            <p class="text-[13px] text-foreground-2">{m.mapHint}</p>
            <div class="grid gap-3 sm:grid-cols-2">
              <label class="grid gap-1 text-[14px] font-medium">{m.latitude}
                <input class="h-11 rounded-md border border-border bg-background px-3 font-normal" inputmode="decimal" data-testid="storefront-latitude" bind:value={latText} />
              </label>
              <label class="grid gap-1 text-[14px] font-medium">{m.longitude}
                <input class="h-11 rounded-md border border-border bg-background px-3 font-normal" inputmode="decimal" data-testid="storefront-longitude" bind:value={lngText} />
              </label>
            </div>
            <div class="flex flex-wrap items-center gap-3">
              <Button variant="outline" class="h-11" disabled={locating} data-testid="storefront-locate" onclick={useMyLocation}>{locating ? m.locating : m.useMyLocation}</Button>
              {#if settings.latitude !== null && settings.longitude !== null && settings.latitude !== undefined && settings.longitude !== undefined}
                <a class="text-[14px] underline" href={mapUrl(settings.latitude, settings.longitude)} target="_blank" rel="noopener noreferrer">{m.mapPreview}</a>
              {/if}
            </div>
          </fieldset>
          <SwitchRow label={m.enabled} bind:checked={settings.enabled} />
          <SwitchRow label={m.accepting} bind:checked={settings.accepting} />
          <SwitchRow label={m.payQris} bind:checked={settings.pay_qris} />
          <SwitchRow label={m.payTransfer} bind:checked={settings.pay_transfer} />
          <SwitchRow label={m.payCod} bind:checked={settings.pay_cod} />
          <SwitchRow label={m.shipPickup} bind:checked={settings.ship_pickup} />
          <SwitchRow label={m.shipCourier} bind:checked={settings.ship_courier} />
          <SwitchRow label={m.shipOwn} bind:checked={settings.ship_own} />
          <Button class="h-12" disabled={busy} data-testid="storefront-save" onclick={saveSettings}>{m.save}</Button>
        </div>
      </Panel>
    {:else if tab === "rates"}
      <Panel title={m.tabs.rates}>
        {#if rates.length === 0}<p class="text-[14px] text-foreground-2">{m.ratesEmpty}</p>{/if}
        <ul class="grid gap-2">
          {#each rates as r (r.id)}
            <li class="flex items-center justify-between gap-2 text-[14px]"><span>{r.city} · <span class="num">{formatIDR(r.fee)}</span>{r.eta_days ? ` · ${fill(messages.storefront.shop.eta, { days: r.eta_days })}` : ""}</span><Button variant="outline" class="h-9" onclick={() => removeRate(r.id)}>{m.removeRate}</Button></li>
          {/each}
        </ul>
        <div class="grid gap-2 sm:grid-cols-4">
          <input class="h-11 rounded-md border border-border bg-background px-3" placeholder={m.city} bind:value={newRate.city} />
          <input type="number" min="0" class="h-11 rounded-md border border-border bg-background px-3" placeholder={m.fee} bind:value={newRate.fee} />
          <input type="number" min="0" class="h-11 rounded-md border border-border bg-background px-3" placeholder={m.eta} bind:value={newRate.eta} />
          <Button class="h-11" disabled={busy} onclick={addRate}>{m.addRate}</Button>
        </div>
      </Panel>
    {:else}
      <Panel title={m.tabs.links}>
        {#if links.length === 0}<p class="text-[14px] text-foreground-2">{m.linksEmpty}</p>{/if}
        <ul class="grid gap-2">
          {#each links as l (l.id)}
            <li class="flex items-center justify-between gap-2 text-[14px]"><span>{l.label} · {l.url} · {fill(m.clicks, { count: l.clicks })}</span><Button variant="outline" class="h-9" onclick={() => removeLink(l.id)}>{m.removeLink}</Button></li>
          {/each}
        </ul>
        <div class="grid gap-2 sm:grid-cols-4">
          <select class="h-11 rounded-md border border-border bg-background px-3" bind:value={newLink.kind}>{#each Object.entries(m.linkKinds) as [k, label] (k)}<option value={k}>{label}</option>{/each}</select>
          <input class="h-11 rounded-md border border-border bg-background px-3" placeholder={m.linkLabel} bind:value={newLink.label} />
          <input class="h-11 rounded-md border border-border bg-background px-3" placeholder={m.linkUrlField} bind:value={newLink.url} />
          <Button class="h-11" disabled={busy} onclick={addLink}>{m.addLink}</Button>
        </div>
      </Panel>
    {/if}
  {/if}
</div>
