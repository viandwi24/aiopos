<script lang="ts">
// Pesan lewat QR (MOD-04): the QR of every table, to print or download, the switch "terima pesanan" and a new QR when
// a printed one should stop working. Nothing is required: the QR of each table exists the first time this page opens.
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import { toast } from "@pos/ui/ui/sonner";
import QrCodeIcon from "phosphor-svelte/lib/QrCode";
import { tick, untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import type { ApiProblem } from "#lib/catalog/errors.js";
import { fill } from "#lib/catalog/text.js";
import { QrOrderApi, type QrOverview, type QrTable, qrProblemText } from "#lib/qr-order/admin-api.js";
import { orderUrl } from "#lib/qr-order/cart.js";
import { qrFileName, qrSvgFile } from "#lib/qr-order/qr.js";
import QrCode from "#lib/qr-order/qr-code.svelte";
import { businessStore } from "#lib/shell/instance.js";
import ConfirmDialog from "#lib/ui/confirm-dialog.svelte";
import EmptyState from "#lib/ui/empty-state.svelte";
import PageHeader from "#lib/ui/page-header.svelte";

const m = messages.qrOrder.admin;
const api = new QrOrderApi(makeApiClient(), () => session.businessId);

let outlet = $state<string | null>(null);
let accepting = $state(true);
let tables = $state<QrTable[]>([]);
let ttl = $state(0);
let payMode = $state<"later" | "now">("later");
let payNowAvailable = $state(false);
let categoryFilter = $state(false);
let chosen = $state<string[]>([]);
let categories = $state<QrOverview["categories"]>([]);
let products = $state<QrOverview["products"]>([]);
let search = $state("");
const TTLS = [0, 3, 6, 12, 24] as const;
const shownProducts = $derived(
  products.filter((p) => p.name.toLowerCase().includes(search.trim().toLowerCase())).slice(0, 60),
);
const hhmm = (iso: string) =>
  new Date(iso).toLocaleString("id-ID", {
    day: "numeric",
    month: "short",
    hour: "2-digit",
    minute: "2-digit",
  });
let loading = $state(true);
let problem = $state<ApiProblem | null>(null);
let busy = $state(false);
let rotating = $state<QrTable | null>(null);
let confirmOpen = $state(false);
let printing = $state<QrTable[]>([]);
let run = 0;

const outlets = $derived(businessStore.outlets);
const notActive = $derived(problem?.code === "module_not_active");
const forbidden = $derived(problem?.status === 403 && !notActive);
const urlOf = (t: QrTable) => orderUrl(location.origin, t.token);

// Opened directly (refresh), the outlets arrive after mount: wait for them, then pick the first.
$effect(() => {
  if (!businessStore.ready || outlet !== null) return;
  outlet = outlets[0]?.id ?? null;
  untrack(() => void load());
});

async function load() {
  const mine = ++run;
  if (!outlet) {
    loading = false;
    return;
  }
  loading = true;
  const r = await api.overview(outlet);
  if (mine !== run) return;
  loading = false;
  if (!r.ok) {
    problem = r.problem;
    return;
  }
  problem = null;
  accepting = r.data.accepting;
  tables = r.data.tables;
  ttl = r.data.token_ttl_hours;
  payMode = r.data.pay_mode;
  payNowAvailable = r.data.pay_now_available;
  categoryFilter = r.data.category_filter;
  chosen = [...r.data.category_ids];
  categories = r.data.categories;
  products = r.data.products;
}

async function setTtl(hours: number) {
  if (busy || hours === ttl) return;
  busy = true;
  const r = await api.updateSettings({ token_ttl_hours: hours as 0 | 3 | 6 | 12 | 24 });
  busy = false;
  if (!r.ok) return void toast.error(qrProblemText(r.problem));
  ttl = hours;
  toast.success(m.savedSetting);
  await load();
}

async function setPayMode(next: "later" | "now") {
  if (busy || next === payMode) return;
  busy = true;
  const r = await api.updateSettings({ pay_mode: next });
  busy = false;
  if (!r.ok) return void toast.error(qrProblemText(r.problem));
  payMode = next;
  toast.success(m.savedSetting);
}

async function saveCategories() {
  if (busy) return;
  if (categoryFilter && chosen.length === 0) return void toast.error(m.categoriesNone);
  busy = true;
  const r = await api.updateSettings({ category_filter: categoryFilter, category_ids: chosen });
  busy = false;
  if (!r.ok) return void toast.error(qrProblemText(r.problem));
  toast.success(m.categoriesSaved);
}

function pickCategory(id: string, on: boolean) {
  chosen = on ? [...chosen, id] : chosen.filter((x) => x !== id);
}

async function setSoldOut(productId: string, soldOut: boolean) {
  const r = await api.setAvailable(productId, !soldOut);
  if (!r.ok) return void toast.error(qrProblemText(r.problem));
  products = products.map((p) => (p.id === productId ? { ...p, sold_out: soldOut } : p));
}

async function toggle() {
  if (busy) return;
  busy = true;
  const next = !accepting;
  const r = await api.setAccepting(next);
  busy = false;
  if (!r.ok) return void toast.error(qrProblemText(r.problem));
  accepting = next;
  toast.success(m.acceptingSaved);
}

async function rotate() {
  const t = rotating;
  rotating = null;
  confirmOpen = false;
  if (!t) return;
  const r = await api.rotate(t.table_id);
  if (!r.ok) return void toast.error(qrProblemText(r.problem));
  toast.success(fill(m.rotated, { table: t.name }));
  await load();
}

function download(t: QrTable) {
  const svg = qrSvgFile(urlOf(t), t.name);
  if (!svg) return void toast.error(m.noQr);
  const href = URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" }));
  const a = document.createElement("a");
  a.href = href;
  a.download = qrFileName(t.name);
  a.click();
  URL.revokeObjectURL(href);
}

async function print(list: QrTable[]) {
  printing = list;
  document.body.classList.add("qr-printing");
  await tick();
  window.addEventListener(
    "afterprint",
    () => {
      document.body.classList.remove("qr-printing");
      printing = [];
    },
    { once: true },
  );
  window.print();
}
</script>

<svelte:head><title>{m.title}</title></svelte:head>

<main class="grid gap-[14px]">
  <PageHeader title={m.title} lead={m.lead}>
    {#snippet actions()}
      {#if outlets.length > 1}
        <label class="flex items-center gap-2 text-[13px]">
          {m.outlet}
          <select class="h-9 rounded-md border border-border bg-background px-2" bind:value={outlet} onchange={() => void load()} data-testid="qr-outlet">
            {#each outlets as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
          </select>
        </label>
      {/if}
      {#if tables.length > 0}
        <Button variant="outline" onclick={() => void print(tables)} data-testid="qr-print-all">{m.printAll}</Button>
      {/if}
    {/snippet}
  </PageHeader>

  {#if notActive}
    <Alert data-testid="qr-not-active"><AlertDescription>{m.notActive} <a class="underline" href="/admin/modul">{m.toModules}</a></AlertDescription></Alert>
  {:else if forbidden}
    <Alert variant="destructive" role="alert"><AlertDescription>{m.forbidden}</AlertDescription></Alert>
  {:else if problem}
    <Alert variant="destructive" role="alert"><AlertDescription>{qrProblemText(problem)}</AlertDescription></Alert>
  {:else if loading}
    <div class="grid gap-2" aria-label={m.loading}><Skeleton class="h-16" /><Skeleton class="h-40" /></div>
  {:else}
    <section class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card p-4" data-testid="qr-switch">
      <div class="grid gap-0.5">
        <p class="text-[15px] font-semibold">{m.accepting}</p>
        <p class="text-[13px] text-foreground-2">{accepting ? m.acceptingOn : m.acceptingOff}</p>
      </div>
      <Button variant={accepting ? "outline" : "default"} disabled={busy} onclick={() => void toggle()} role="switch" aria-checked={accepting} data-testid="qr-accepting">
        {accepting ? m.accepting + ": ON" : m.accepting + ": OFF"}
      </Button>
    </section>

    <section class="grid gap-4 rounded-lg border border-border bg-card p-4" data-testid="qr-settings">
      <h2 class="text-[15px] font-semibold">{m.settingsTitle}</h2>

      <fieldset class="grid gap-1.5">
        <legend class="text-[13px] font-medium">{m.ttlLabel}</legend>
        <div class="flex flex-wrap gap-1.5" role="radiogroup" aria-label={m.ttlLabel}>
          {#each TTLS as h (h)}
            <Button size="sm" variant={ttl === h ? "default" : "outline"} disabled={busy} role="radio" aria-checked={ttl === h} onclick={() => void setTtl(h)} data-testid={`qr-ttl-${h}`}>
              {h === 0 ? m.ttlNone : fill(m.ttlHours, { hours: String(h) })}
            </Button>
          {/each}
        </div>
        <p class="text-[12px] text-muted-foreground">{m.ttlHint}</p>
      </fieldset>

      <fieldset class="grid gap-1.5">
        <legend class="text-[13px] font-medium">{m.payLabel}</legend>
        <div class="flex flex-wrap gap-1.5" role="radiogroup" aria-label={m.payLabel}>
          <Button size="sm" variant={payMode === "later" ? "default" : "outline"} disabled={busy} role="radio" aria-checked={payMode === "later"} onclick={() => void setPayMode("later")} data-testid="qr-pay-later">{m.payLater}</Button>
          <Button size="sm" variant={payMode === "now" ? "default" : "outline"} disabled={busy || !payNowAvailable} role="radio" aria-checked={payMode === "now"} onclick={() => void setPayMode("now")} data-testid="qr-pay-now">{m.payNow}</Button>
        </div>
        <p class="text-[12px] text-muted-foreground">{payMode === "now" ? m.payNowHint : m.payLaterHint}</p>
        {#if !payNowAvailable}<p class="text-[12px] text-muted-foreground" data-testid="qr-pay-now-off">{m.payNowOff}</p>{/if}
      </fieldset>

      <fieldset class="grid gap-1.5">
        <legend class="text-[13px] font-medium">{m.categoriesLabel}</legend>
        <label class="flex items-center gap-2 text-[14px]">
          <input type="checkbox" class="size-4" bind:checked={categoryFilter} data-testid="qr-category-filter" />
          {m.categoriesOnly}
        </label>
        {#if categoryFilter}
          <ul class="grid gap-1 sm:grid-cols-2" data-testid="qr-categories">
            {#each categories as c (c.id)}
              <li>
                <label class="flex items-center gap-2 text-[14px]">
                  <input type="checkbox" class="size-4" checked={chosen.includes(c.id)} onchange={(e) => pickCategory(c.id, e.currentTarget.checked)} />
                  {c.name}
                </label>
              </li>
            {/each}
          </ul>
        {/if}
        <p class="text-[12px] text-muted-foreground">{m.categoriesHint}</p>
        <div><Button size="sm" variant="outline" disabled={busy} onclick={() => void saveCategories()} data-testid="qr-categories-save">{m.categoriesSave}</Button></div>
      </fieldset>

      <fieldset class="grid gap-1.5">
        <legend class="text-[13px] font-medium">{m.soldOutTitle}</legend>
        <p class="text-[12px] text-muted-foreground">{m.soldOutLead}</p>
        <input type="search" class="h-9 max-w-xs rounded-md border border-border bg-background px-2 text-[14px]" placeholder={m.soldOutSearch} aria-label={m.soldOutSearch} bind:value={search} />
        {#if shownProducts.length === 0}
          <p class="text-[13px] text-foreground-2">{m.soldOutNone}</p>
        {:else}
          <ul class="grid gap-1 sm:grid-cols-2" data-testid="qr-products">
            {#each shownProducts as p (p.id)}
              <li class="flex items-center justify-between gap-2 rounded-md border border-border px-3 py-1.5">
                <span class="min-w-0 truncate text-[14px]">{p.name}</span>
                <Button size="sm" variant={p.sold_out ? "destructive" : "outline"} role="switch" aria-checked={p.sold_out} onclick={() => void setSoldOut(p.id, !p.sold_out)} data-testid={`qr-soldout-${p.id}`}>
                  {p.sold_out ? m.soldOutOn : m.soldOutOff}
                </Button>
              </li>
            {/each}
          </ul>
        {/if}
      </fieldset>
    </section>

    {#if tables.length === 0}
      <EmptyState icon={QrCodeIcon} title={m.empty} description={m.emptyLead} testid="qr-empty">
        {#snippet action()}<Button variant="outline" href="/admin/meja">{m.toTables}</Button>{/snippet}
      </EmptyState>
    {:else}
      <ul class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" data-testid="qr-tables">
        {#each tables as t (t.table_id)}
          <li class="grid gap-3 rounded-lg border border-border bg-card p-4" data-testid={`qr-table-${t.table_id}`}>
            <div class="flex items-center justify-between gap-2">
              <div class="grid">
                <span class="text-[16px] font-semibold">{t.name}</span>
                {#if t.area_name}<span class="text-[13px] text-muted-foreground">{t.area_name}</span>{/if}
              </div>
              <div class="flex flex-wrap justify-end gap-1">
                {#if t.expired}<Badge variant="destructive" data-testid="qr-expired-badge">{m.expiredBadge}</Badge>{/if}
                {#if t.pending > 0}<Badge>{fill(m.pending, { count: String(t.pending) })}</Badge>{/if}
              </div>
            </div>
            {#if t.expired}
              <p class="text-[12px] text-destructive">{m.expiredHint}</p>
            {:else if t.expires_at}
              <p class="text-[12px] text-muted-foreground">{fill(m.validUntil, { time: hhmm(t.expires_at) })}</p>
            {/if}
            <QrCode url={urlOf(t)} label={t.name} class="mx-auto w-full max-w-[200px] rounded-md border border-border" />
            <p class="break-all text-[12px] text-muted-foreground"><span class="font-medium">{m.link}:</span> {urlOf(t)}</p>
            <div class="flex flex-wrap gap-1.5">
              <Button size="sm" onclick={() => void print([t])}>{m.print}</Button>
              <Button size="sm" variant="outline" onclick={() => download(t)}>{m.download}</Button>
              <Button size="sm" variant="ghost" onclick={() => { rotating = t; confirmOpen = true; }}>{m.rotate}</Button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</main>

<!-- What the printer gets: one card per table, nothing else on the page (see the print rules below). -->
<div class="qr-sheet hidden" aria-hidden="true">
  {#each printing as t (t.table_id)}
    <section class="qr-card">
      <p class="qr-name">{t.name}</p>
      <QrCode url={urlOf(t)} label={t.name} class="qr-img" />
      <p class="qr-hint">{m.scanHint}</p>
    </section>
  {/each}
</div>

{#if rotating}
  <ConfirmDialog
    bind:open={confirmOpen}
    title={fill(m.rotateConfirmTitle, { table: rotating.name })}
    description={m.rotateConfirm}
    confirmLabel={m.rotateYes}
    destructive
    onconfirm={() => void rotate()}
  />
{/if}

<style>
  @media print {
    :global(body.qr-printing *) {
      visibility: hidden;
    }
    :global(body.qr-printing .qr-sheet),
    :global(body.qr-printing .qr-sheet *) {
      visibility: visible;
    }
    :global(body.qr-printing .qr-sheet) {
      display: grid;
      position: absolute;
      inset: 0 auto auto 0;
      width: 100%;
      background: #fff;
    }
    :global(.qr-card) {
      break-inside: avoid;
      page-break-after: always;
      display: grid;
      justify-items: center;
      gap: 12mm;
      padding: 20mm 10mm;
      color: #000;
    }
    :global(.qr-name) {
      font-size: 36pt;
      font-weight: 700;
    }
    :global(.qr-img) {
      width: 120mm;
      height: 120mm;
    }
    :global(.qr-hint) {
      font-size: 18pt;
    }
  }
</style>
