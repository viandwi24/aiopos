<script lang="ts">
// A-04 home "Hari ini" (CORE-32): today's figures from the sales summary in the business zone, the tablets,
// the first steps for a new business, and the cards of the modules that are on (owner.home_cards slot; this
// page knows no module by name). Every figure is read from the server; nothing is added up here.
import { formatIDR } from "@pos/ui";
import { Slot } from "@pos/ui/modules";
import { Alert, AlertDescription } from "@pos/ui/ui/alert";
import { Badge } from "@pos/ui/ui/badge";
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import ArrowClockwiseIcon from "phosphor-svelte/lib/ArrowClockwise";
import ArrowRightIcon from "phosphor-svelte/lib/ArrowRight";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import CircleIcon from "phosphor-svelte/lib/Circle";
import DeviceTabletIcon from "phosphor-svelte/lib/DeviceTablet";
import InfoIcon from "phosphor-svelte/lib/Info";
import StarIcon from "phosphor-svelte/lib/Star";
import { onMount } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { session } from "#lib/api/session.svelte.js";
import { fill } from "#lib/catalog/text.js";
import { DevicesApi } from "#lib/devices/api.js";
import { HomeApi } from "#lib/home/api.js";
import { HomeStore } from "#lib/home/home.svelte.js";
import { deviceHealth, greeting, longDay, notSyncedText, type Trend, trend } from "#lib/home/summary.js";
import { registry } from "#lib/modules.js";
import SetupBanner from "#lib/onboarding/setup/ui/setup-banner.svelte";
import { refundAttention } from "#lib/piti/attention.svelte.js";
import { modulesStore } from "#lib/platform/instance.js";
import { ReviewsApi } from "#lib/reviews/api.js";
import { businessStore } from "#lib/shell/instance.js";
import PageHeader from "#lib/ui/page-header.svelte";
import Panel from "#lib/ui/panel.svelte";

const m = messages.home;
const client = makeApiClient();
const store = new HomeStore(
  new HomeApi(client, () => session.businessId),
  new DevicesApi(client, () => session.businessId),
  () => businessStore.timezone,
);

const reviewsApi = new ReviewsApi(client, () => session.businessId);
let newReviews = $state<{ n: number; avg: string } | null>(null);

const REFRESH_MS = 60_000;
const role = $derived(session.business?.role ?? null);
const manages = $derived(role === "owner" || role === "manager");
const hasCards = $derived(registry.entries("owner.home_cards").length > 0);

const today = $derived(store.today);
const health = $derived(store.devices ? deviceHealth(store.devices) : null);
const notSynced = $derived(notSyncedText(today?.devices_not_synced));

const steps = $derived(
  manages
    ? [
        { id: "product", done: store.hasProducts === true, href: "/admin/produk", ...m.start.product },
        { id: "device", done: (health?.active ?? 0) > 0, href: "/admin/perangkat", ...m.start.device },
        // Done once a sale shows today or yesterday, so a shop that is already running never sees the panel again.
        {
          id: "sale",
          done: (store.today?.order_count ?? 0) > 0 || (store.yesterday?.order_count ?? 0) > 0,
          href: "/admin/transaksi",
          ...m.start.sale,
        },
      ]
    : [],
);
const stepsKnown = $derived(store.hasProducts !== null && store.devices !== null && store.today !== null);
const stepsDone = $derived(steps.filter((s) => s.done).length);

function stat(now: number | undefined, before: number | undefined): Trend | null {
  return now === undefined || before === undefined ? null : trend(now, before);
}

function clock(at: Date): string {
  return at.toLocaleTimeString("id-ID", {
    hour: "2-digit",
    minute: "2-digit",
    timeZone: businessStore.timezone,
  });
}

let loadedFor = "";
async function loadReviews() {
  if (!session.can("report.view")) return;
  const r = await reviewsApi.list({ limit: 1 });
  newReviews =
    r.ok && r.data.enabled && r.data.summary.recent_count > 0
      ? {
          n: r.data.summary.recent_count,
          avg: r.data.summary.average.toLocaleString("id-ID", {
            minimumFractionDigits: 1,
            maximumFractionDigits: 1,
          }),
        }
      : null;
}

function load() {
  void store.load({ setup: manages });
  void loadReviews();
}

onMount(() => {
  const timer = setInterval(load, REFRESH_MS);
  return () => clearInterval(timer);
});

// Read once the business zone is known (the frame reads it); before that "today" could be the wrong day.
$effect(() => {
  const key = `${session.businessId}|${businessStore.timezone}`;
  if (!businessStore.ready || key === loadedFor) return;
  loadedFor = key;
  load();
});

const trendClass = { up: "text-success-text", down: "text-destructive-text", flat: "text-muted-foreground" };
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-[14px]">
  <PageHeader
    eyebrow={`${greeting(businessStore.timezone)}${session.userName ? `, ${session.userName.split(" ")[0]}` : ""}`}
    title={m.title}
    lead={store.day ? fill(m.lead, { day: longDay(store.day) }) : undefined}
  >
    {#snippet actions()}
      {#if store.updatedAt}
        <span class="text-[13px] text-muted-foreground">{fill(m.updated, { time: clock(store.updatedAt) })}</span>
      {/if}
      <Button variant="outline" size="sm" onclick={load} aria-label={m.refresh}>
        <ArrowClockwiseIcon aria-hidden="true" />{m.refresh}
      </Button>
    {/snippet}
  </PageHeader>

  {#if manages}<SetupBanner />{/if}
  {#if refundAttention.count > 0}
    <Alert variant="destructive" data-testid="home-refund-attention">
      <AlertDescription class="flex flex-wrap items-center justify-between gap-3">
        {fill(messages.piti.refunds.homeAlert, { n: refundAttention.count })}
        <Button size="sm" variant="outline" href="/admin/pembayaran/digital">{messages.piti.refunds.homeOpen}</Button>
      </AlertDescription>
    </Alert>
  {/if}

  {#if notSynced}
    <div class="flex items-start gap-2.5 rounded-lg border border-brand-soft-border bg-brand-soft px-3.5 py-2.5 text-[14px] text-brand-soft-text" role="status">
      <InfoIcon class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
      <p>{notSynced}</p>
    </div>
  {/if}

  <!-- PAR-10: new receipt reviews, only while the feature is on and there is something new. -->
  {#if newReviews}
    <a
      href="/admin/ulasan"
      class="flex items-start gap-2.5 rounded-lg border border-brand-soft-border bg-brand-soft px-3.5 py-2.5 text-[14px] text-brand-soft-text outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      data-testid="home-reviews-card"
    >
      <StarIcon class="mt-0.5 size-4 shrink-0" weight="fill" aria-hidden="true" />
      <p>{fill(messages.reviews.homeCard.text, { n: newReviews.n, avg: newReviews.avg })} <span class="font-medium underline">{messages.reviews.homeCard.open}</span></p>
    </a>
  {/if}

  <!-- Stat strip (DESIGN 3.6): one panel, cells divided by a line, mono figures, change against yesterday. -->
  <section aria-label={m.stats.label} class="overflow-hidden rounded-xl border border-border bg-card" data-testid="today-stats">
    {#if store.salesError && !today}
      <div class="flex flex-wrap items-center justify-between gap-3 p-4" role="alert">
        <p class="text-foreground-2">{store.salesError}</p>
        {#if store.salesError !== m.salesForbidden}
          <Button size="sm" variant="outline" onclick={load}>{m.retry}</Button>
        {/if}
      </div>
    {:else}
      {@const cells = [
        { id: "sales", label: m.stats.sales, value: today ? formatIDR(today.total_sales ?? 0) : null, change: stat(today?.total_sales, store.yesterday?.total_sales) },
        { id: "orders", label: m.stats.orders, value: today ? String(today.order_count ?? 0) : null, change: stat(today?.order_count, store.yesterday?.order_count) },
        { id: "average", label: m.stats.average, value: today ? formatIDR(today.average_order ?? 0) : null, change: stat(today?.average_order, store.yesterday?.average_order) },
        { id: "discounts", label: m.stats.discounts, value: today ? formatIDR(today.discounts ?? 0) : null, change: null },
      ]}
      <div class="grid grid-cols-2 lg:grid-cols-4">
        {#each cells as cell, i (cell.id)}
          <div
            class="grid gap-1 px-4 py-3.5 {i % 2 === 1 ? 'border-s border-border-2' : ''} {i >= 2 ? 'border-t border-border-2 lg:border-t-0' : ''} {i === 2 ? 'lg:border-s' : ''}"
            data-testid={`stat-${cell.id}`}
          >
            <p class="text-[13px] text-muted-foreground">{cell.label}</p>
            {#if cell.value === null}
              <Skeleton class="h-7 w-28" aria-label={m.loading} />
            {:else}
              <p class="num text-[20px] font-medium tracking-[-0.5px] sm:text-[22px]">{cell.value}</p>
            {/if}
            {#if cell.id !== "discounts" && today}
              <p class="text-xs">
                {#if cell.change}
                  <span class="num {trendClass[cell.change.direction]}">{cell.change.text}</span>
                  <span class="text-muted-foreground"> {m.stats.vsYesterday}</span>
                {:else}
                  <span class="text-muted-foreground">{m.stats.noCompare}</span>
                {/if}
              </p>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
  </section>

  <div class="grid items-start gap-[14px] lg:grid-cols-[2fr_1fr]">
    <div class="grid gap-[14px]">
      {#if manages && stepsKnown && stepsDone < steps.length}
        <Panel title={m.start.title} description={fill(m.start.progress, { done: stepsDone, total: steps.length })} testid="start-steps">
          <ol class="grid divide-y divide-border-2">
            {#each steps as step (step.id)}
              <li class="flex flex-wrap items-center gap-3 py-2.5" data-testid={`step-${step.id}`} data-done={step.done}>
                {#if step.done}
                  <CheckCircleIcon class="size-5 shrink-0 text-success-text" weight="fill" aria-hidden="true" />
                {:else}
                  <CircleIcon class="size-5 shrink-0 text-muted-foreground-2" aria-hidden="true" />
                {/if}
                <div class="grid min-w-0 flex-1 gap-0.5">
                  <p class="text-[14px] font-medium {step.done ? 'text-muted-foreground line-through' : ''}">{step.title}</p>
                  {#if !step.done}<p class="text-[13px] text-muted-foreground">{step.about}</p>{/if}
                </div>
                {#if step.done}
                  <Badge variant="success">{m.start.done}</Badge>
                {:else}
                  <Button size="sm" variant="outline" href={step.href}>{step.action}<ArrowRightIcon aria-hidden="true" /></Button>
                {/if}
              </li>
            {/each}
          </ol>
          <p class="text-[13px] text-muted-foreground" data-testid="start-staff-optional">
            {m.start.staffOptional} <a href="/admin/staf" class="font-medium text-primary-strong hover:text-primary-hover">{m.start.staffAction}</a>
          </p>
        </Panel>
      {/if}

      {#if today}
        <Panel title={m.breakdown.title} testid="today-breakdown">
          {@const rows = [
            { label: m.breakdown.gross, value: today.gross_sales ?? 0 },
            { label: m.breakdown.discounts, value: -(today.discounts ?? 0) },
            { label: m.breakdown.refunds, value: -(today.refunds ?? 0) },
            { label: m.breakdown.net, value: today.net_sales ?? 0, strong: true },
            { label: m.breakdown.service, value: today.service_charge ?? 0 },
            { label: m.breakdown.tax, value: today.tax ?? 0 },
            { label: m.breakdown.total, value: today.total_sales ?? 0, strong: true },
          ]}
          <dl class="grid divide-y divide-border-2 text-[14px]">
            {#each rows as row (row.label)}
              <div class="flex items-center justify-between gap-3 py-2">
                <dt class={row.strong ? "font-semibold" : "text-foreground-2"}>{row.label}</dt>
                <dd class="num {row.strong ? 'font-semibold' : ''}">
                  {row.value < 0 ? `−${formatIDR(-row.value)}` : formatIDR(row.value)}
                </dd>
              </div>
            {/each}
            <div class="flex items-center justify-between gap-3 py-2">
              <dt class="text-foreground-2">{m.breakdown.payments}</dt>
              <dd class="num">{today.payment_count ?? 0}</dd>
            </div>
          </dl>
          <p class="text-xs text-muted-foreground">{m.breakdown.netNote}</p>
        </Panel>
      {:else if store.salesLoading}
        <Skeleton class="h-56 w-full rounded-xl" aria-label={m.loading} />
      {/if}
    </div>

    <div class="grid gap-[14px]">
      {#if store.devices !== null || store.devicesError}
        <Panel title={m.devices.title} testid="home-devices">
          {#snippet action()}
            <a href="/admin/perangkat" class="text-primary-strong hover:text-primary-hover">{m.devices.manage}</a>
          {/snippet}
          {#if store.devicesError}
            <p class="text-[14px] text-foreground-2" role="alert">{store.devicesError}</p>
          {:else if health && health.active === 0}
            <div class="grid justify-items-start gap-2">
              <p class="text-[14px] text-foreground-2">{m.devices.none}</p>
              <Button size="sm" href="/admin/perangkat"><DeviceTabletIcon aria-hidden="true" />{m.devices.pair}</Button>
            </div>
          {:else if health}
            <dl class="grid grid-cols-3 gap-2">
              <div class="grid gap-0.5">
                <dt class="text-xs text-muted-foreground">{m.devices.active}</dt>
                <dd class="num text-[20px] font-medium">{health.active}</dd>
              </div>
              <div class="grid gap-0.5">
                <dt class="text-xs text-muted-foreground">{m.devices.idle}</dt>
                <dd class="num text-[20px] font-medium {health.idle > 0 ? 'text-warning-text' : ''}">{health.idle}</dd>
              </div>
              <div class="grid gap-0.5">
                <dt class="text-xs text-muted-foreground">{m.devices.unsynced}</dt>
                <dd class="num text-[20px] font-medium {health.unsynced > 0 ? 'text-warning-text' : ''}">{health.unsynced}</dd>
              </div>
            </dl>
            <p class="text-[13px] {health.pendingTotal > 0 ? 'text-warning-text' : 'text-muted-foreground'}">
              {health.pendingTotal > 0 ? fill(m.devices.pending, { n: health.pendingTotal }) : m.devices.allGood}
            </p>
          {/if}
        </Panel>
      {/if}
    </div>
  </div>

  <section aria-label={messages.platform.home.cardsLabel} class="grid gap-3">
    <h2 class="text-[15px] font-semibold">{m.cards.title}</h2>
    <div class="grid items-start gap-[14px] [grid-template-columns:repeat(auto-fill,minmax(320px,1fr))]" data-testid="home-cards">
      <Slot name="owner.home_cards" />
    </div>
    <!-- "No cards" is only true once the module list has been read; before that, or after a failed read, it is not. -->
    {#if modulesStore.error}
      <div class="flex flex-wrap items-center gap-3" role="alert" data-testid="home-modules-error">
        <p>{modulesStore.error}</p>
        <Button variant="outline" size="sm" onclick={() => void modulesStore.load()}>{messages.platform.modules.retry}</Button>
      </div>
    {:else if !modulesStore.loaded}
      <Skeleton class="h-16 w-full max-w-sm" aria-label={m.cards.loading} />
    {:else if !hasCards}
      <p class="rounded-xl border border-dashed border-input px-4 py-5 text-[14px] text-foreground-2" data-testid="home-no-cards">
        {m.cards.noCards}
        {#if role === "owner"}<a class="font-medium text-primary-strong hover:text-primary-hover" href="/admin/modul">{m.cards.toModules}</a>{/if}
      </p>
    {/if}
  </section>
</main>
