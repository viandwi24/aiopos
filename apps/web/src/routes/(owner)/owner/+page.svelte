<script lang="ts">
// H-01 "Ringkasan hari ini" on the owner's phone (CORE-32): today's sales against yesterday in the business zone,
// what needs a look (tablets not synced, cash variances, shifts to review) and today's shifts. Every figure is
// read from the server (`/reports/sales-summary`, `/devices`, `/shifts`); nothing is added up here.
import { Button } from "@pos/ui/ui/button";
import { Skeleton } from "@pos/ui/ui/skeleton";
import ArrowClockwiseIcon from "phosphor-svelte/lib/ArrowClockwise";
import CaretRightIcon from "phosphor-svelte/lib/CaretRight";
import CheckCircleIcon from "phosphor-svelte/lib/CheckCircle";
import WarningCircleIcon from "phosphor-svelte/lib/WarningCircle";
import { onMount, untrack } from "svelte";
import { messages } from "#lib";
import { makeApiClient } from "#lib/api/client.js";
import { problemSentence } from "#lib/api/problem.js";
import { session } from "#lib/api/session.svelte.js";
import { billingStore } from "#lib/billing/instance.js";
import TrialBanner from "#lib/billing/trial-banner.svelte";
import { fill } from "#lib/catalog/text.js";
import { CustomersApi } from "#lib/customers/api.js";
import { type Device, DevicesApi } from "#lib/devices/api.js";
import { HomeApi, type SalesSummary } from "#lib/home/api.js";
import { dayIn, daysBefore, longDay, type Trend, trend } from "#lib/home/summary.js";
import { ownerAlerts, phoneAmount } from "#lib/owner/alerts.js";
import ByOutlet from "#lib/owner/by-outlet.svelte";
import { PaymentsApi } from "#lib/payments/api.js";
import { businessStore } from "#lib/shell/instance.js";
import { ShiftsApi } from "#lib/shifts/api.js";
import { type ShiftSummary, shiftProblemText, varianceView } from "#lib/shifts/summary.js";
import { SyncReviewApi } from "#lib/sync-review/api.js";
import { clockIn } from "#lib/time.js";

const m = messages.owner;
const client = makeApiClient();
const home = new HomeApi(client, () => session.businessId);
const devicesApi = new DevicesApi(client, () => session.businessId);
const shiftsApi = new ShiftsApi(client, () => session.businessId);
const customersApi = new CustomersApi(client, () => session.businessId);
const reviewApi = new SyncReviewApi(client, () => session.businessId);
const paymentsApi = new PaymentsApi(client, () => session.businessId);

let day = $state("");
let basis = $state<"accrual" | "cash">("accrual");
let today = $state<SalesSummary | null>(null);
let yesterday = $state<SalesSummary | null>(null);
let salesError = $state<string | null>(null);
let devices = $state<Device[] | null>(null);
let shifts = $state<ShiftSummary[] | null>(null);
let shiftsError = $state<string | null>(null);
let receivablesDue = $state<{ count: number; amount: number } | null>(null);
let syncReviews = $state<number | null>(null);
let orphanPayments = $state<number | null>(null);
let updatedAt = $state<Date | null>(null);
let loading = $state(false);
let latest = 0;

const tz = $derived(businessStore.timezone);
const alerts = $derived(
  ownerAlerts({
    notSynced: today?.devices_not_synced,
    devices,
    shifts,
    receivablesDue,
    syncReviews,
    orphanPayments,
  }),
);
const ready = $derived(today !== null || salesError !== null);

async function load() {
  const mine = ++latest;
  loading = true;
  const d = dayIn(tz);
  day = d;
  const [t, y, dev, sh, due, rev, orph] = await Promise.all([
    home.salesSummary(d, d, undefined, basis),
    home.salesSummary(daysBefore(d, 1), daysBefore(d, 1), undefined, basis),
    devicesApi.list(),
    shiftsApi.list({ from: d, to: d }, null, 50),
    customersApi.dueSummary(d),
    reviewApi.list({ status: "open" }, null, 1),
    paymentsApi.orphans(false),
  ]);
  if (mine !== latest) return;
  loading = false;
  if (t.ok) {
    today = t.data;
    salesError = null;
  } else {
    salesError = t.problem.status === 403 ? m.salesForbidden : problemSentence(t.problem);
  }
  yesterday = y.ok ? y.data : null;
  // A role without device.manage simply has no tablet alerts.
  devices = dev.ok ? (dev.data.items ?? []) : null;
  if (sh.ok) {
    shifts = sh.data.items;
    shiftsError = null;
  } else {
    shifts = null;
    shiftsError = sh.problem.status === 403 ? null : shiftProblemText(sh.problem);
  }
  // Kasbon due today or earlier (CORE-20 rule 5); a role without report.view has no such alert.
  receivablesDue = due.ok ? due.data : null;
  // Roles without the permission simply get no such alert.
  syncReviews = rev.ok ? rev.data.open_count : null;
  orphanPayments = orph.ok ? orph.data.items.length : null;
  updatedAt = new Date();
}

let loadedFor = "";
$effect(() => {
  const key = `${session.businessId}|${tz}`;
  if (!businessStore.ready || key === loadedFor) return;
  loadedFor = key;
  void load();
});

// The trial notice of the owner's home: only the owner reads the subscription, so anyone else sees nothing.
$effect(() => {
  const business = session.businessId;
  if (business === null) return;
  untrack(() => {
    billingStore.reset();
    if (session.can("billing.manage")) void billingStore.load();
  });
});

onMount(() => {
  const timer = setInterval(() => void load(), 60_000);
  return () => clearInterval(timer);
});

function change(now: number | undefined, before: number | undefined): Trend | null {
  return now === undefined || before === undefined ? null : trend(now, before);
}

const trendClass = { up: "text-success-text", down: "text-destructive-text", flat: "text-muted-foreground" };
const alertClass = {
  destructive: "border-destructive bg-destructive-soft text-destructive-text",
  warning: "border-warning bg-warning-soft text-warning-text",
  info: "border-info-border bg-info-soft text-info-text",
};
const varianceClass = {
  success: "text-success-text",
  warning: "text-warning-text",
  destructive: "text-destructive-text",
  hidden: "",
};
</script>

<svelte:head>
  <title>{m.title}</title>
</svelte:head>

<main class="grid gap-3">
  <TrialBanner />
  <header class="flex items-start justify-between gap-3">
    <div class="grid gap-0.5">
      <p class="text-[13px] text-muted-foreground">{session.business?.name ?? ""}</p>
      <h1 class="text-[22px] font-medium tracking-[-0.5px]">{m.today}</h1>
      {#if day}<p class="text-[13px] text-foreground-2">{longDay(day)}</p>{/if}
    </div>
    <Button variant="outline" size="icon" class="size-11" aria-label={m.refresh} disabled={loading} onclick={() => load()}>
      <ArrowClockwiseIcon class="size-5" aria-hidden="true" />
    </Button>
  </header>

  <div class="flex items-center gap-2 text-[13px]" data-testid="owner-basis">
    <span class="text-muted-foreground">{m.basis.label}</span>
    <div class="inline-flex overflow-hidden rounded-md border border-border" role="group" aria-label={m.basis.label}>
      {#each [{ key: "accrual", text: m.basis.accrual }, { key: "cash", text: m.basis.cash }] as o (o.key)}
        <button
          type="button"
          class="min-h-11 px-3 {basis === o.key ? 'bg-muted font-semibold' : ''}"
          aria-pressed={basis === o.key}
          onclick={() => { if (basis !== o.key) { basis = o.key as "accrual" | "cash"; void load(); } }}
        >{o.text}</button>
      {/each}
    </div>
  </div>

  <!-- Big figure first, then two smaller ones (DESIGN 2.6: 28–30 on the owner's phone). -->
  <section class="grid gap-3 rounded-xl border border-border bg-card p-4" aria-label={m.stats.sales} data-testid="owner-stats">
    {#if salesError && !today}
      <p class="text-[14px] text-foreground-2" role="alert">{salesError}</p>
    {:else if !ready}
      <Skeleton class="h-9 w-44" aria-label={m.loading} />
      <Skeleton class="h-12 w-full" />
    {:else if today}
      {@const sales = change(today.total_sales, yesterday?.total_sales)}
      <div class="grid gap-1">
        <p class="text-[13px] text-muted-foreground">{m.stats.sales}</p>
        <p class="num text-[30px] font-medium tracking-[-0.8px]" data-testid="owner-sales">{phoneAmount(today.total_sales ?? 0)}</p>
        <p class="text-xs">
          {#if sales}<span class="num {trendClass[sales.direction]}">{sales.text}</span> <span class="text-muted-foreground">{m.stats.vsYesterday}</span>
          {:else}<span class="text-muted-foreground">{m.stats.noCompare}</span>{/if}
        </p>
      </div>
      <div class="grid grid-cols-2 border-t border-border-2 pt-3">
        {#each [{ id: "orders", label: m.stats.orders, value: String(today.order_count ?? 0), t: change(today.order_count, yesterday?.order_count) }, { id: "average", label: m.stats.average, value: phoneAmount(today.average_order ?? 0), t: change(today.average_order, yesterday?.average_order) }] as cell, i (cell.id)}
          <div class="grid gap-0.5 {i === 1 ? 'border-s border-border-2 ps-3' : ''}">
            <p class="text-[13px] text-muted-foreground">{cell.label}</p>
            <p class="num text-[22px] font-medium tracking-[-0.5px]">{cell.value}</p>
            {#if cell.t}<p class="num text-xs {trendClass[cell.t.direction]}">{cell.t.text}</p>{/if}
          </div>
        {/each}
      </div>
    {/if}
  </section>

  <section class="grid gap-2" aria-labelledby="owner-alerts" data-testid="owner-alerts">
    <h2 id="owner-alerts" class="text-[15px] font-semibold">{m.alerts.title}</h2>
    {#if !ready}
      <Skeleton class="h-14 w-full" />
    {:else if alerts.length === 0}
      <p class="flex items-center gap-2 rounded-xl border border-border bg-card px-4 py-3 text-[14px] text-foreground-2">
        <CheckCircleIcon class="size-5 shrink-0 text-success-text" aria-hidden="true" />{m.alerts.none}
      </p>
    {:else}
      <ul class="grid gap-2">
        {#each alerts as alert (alert.id)}
          <li>
            <a href={alert.href} class="flex min-h-[48px] items-center gap-2.5 rounded-xl border px-3.5 py-2.5 text-[14px] {alertClass[alert.tone]}">
              <WarningCircleIcon class="size-5 shrink-0" aria-hidden="true" />
              <span class="flex-1">{alert.text}</span>
              <CaretRightIcon class="size-4 shrink-0" aria-hidden="true" />
            </a>
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  <ByOutlet {day} />

  {#if shifts !== null || shiftsError}
    <section class="grid gap-2 rounded-xl border border-border bg-card p-4" aria-labelledby="owner-shifts">
      <div class="flex items-center justify-between gap-3">
        <h2 id="owner-shifts" class="text-[15px] font-semibold">{m.shifts.title}</h2>
        <a href="/admin/shift" class="text-[13px] text-brand-text">{m.shifts.all}</a>
      </div>
      {#if shiftsError}
        <p class="text-[14px] text-destructive-text" role="alert">{shiftsError}</p>
      {:else if shifts && shifts.length === 0}
        <p class="text-[14px] text-muted-foreground">{m.shifts.none}</p>
      {:else if shifts}
        <ul class="grid divide-y divide-border-2">
          {#each shifts as s (s.id)}
            {@const v = varianceView(s.variance)}
            <li>
              <a href={`/admin/shift/${s.id}`} class="flex min-h-[48px] items-center justify-between gap-3 py-2">
                <span class="grid gap-0.5">
                  <span class="text-[14px] font-medium">{s.device_code} · {s.opened_by.name}</span>
                  <span class="num text-xs text-muted-foreground">
                    {s.status === "open" ? fill(m.shifts.open, { time: clockIn(s.opened_at, tz) }) : fill(m.shifts.closed, { time: clockIn(s.closed_at, tz) })}
                  </span>
                </span>
                {#if v.tone !== "hidden"}
                  <span class="num text-[14px] font-medium {varianceClass[v.tone]}">{v.amount} <span class="text-xs font-normal">{v.label}</span></span>
                {/if}
              </a>
            </li>
          {/each}
        </ul>
      {/if}
    </section>
  {/if}

  {#if updatedAt}
    <p class="text-center text-xs text-muted-foreground">{fill(m.updated, { time: clockIn(updatedAt.toISOString(), tz) })}</p>
  {/if}
</main>
